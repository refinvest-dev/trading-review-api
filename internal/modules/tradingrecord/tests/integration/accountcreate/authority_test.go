package accountcreate_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// Matches the Member authority control store's compare-and-set on the Core primary.
const setAllowed = "UPDATE auth_member_access SET allowed=$1,revision=revision+1 WHERE member_id=$2 AND revision=$3"

func TestAccountCreationRejectsMemberBlockBeforeCreationTx(t *testing.T) {
	for _, restored := range []bool{false, true} {
		name := "blocked"
		want := command.ErrAuthorityDenied
		if restored {
			name = "re-enabled with newer revision"
			want = command.ErrAuthorityUnavailable
		}

		t.Run(name, func(t *testing.T) {
			h := setup(t)
			checks := 0
			service := h.service(t, func(ctx context.Context, scope *database.Scope, event string) error {
				if event != "before authority" {
					return nil
				}

				checks++
				if checks == 2 {
					// The advisory miss already finished. The known revision is now stale.
					h.exec(t, setAllowed, false, owner, 1)
					if restored {
						h.exec(t, setAllowed, true, owner, 2)
					}
				}

				return nil
			})

			result, err := service.Execute(h.ctx, request())
			if !errors.Is(err, want) || result != (command.Result{}) || h.ids.Load() != 1001 {
				t.Fatalf("unexpected result after permission change: %+v %v", result, err)
			}
			h.assertEmpty(t)
		})
	}
}

func TestMemberBlockCommitWinsAgainstAccountReplay(t *testing.T) {
	h := setup(t)
	if _, err := h.service(t, nil).Execute(h.ctx, request()); err != nil {
		t.Fatal(err)
	}

	blocker, err := h.other.Begin(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blocker.Rollback(context.Background()) }()

	var blockerPID int32
	if err := blocker.QueryRow(h.ctx, "SELECT pg_backend_pid()").Scan(&blockerPID); err != nil {
		t.Fatal(err)
	}
	if tag, err := blocker.Exec(h.ctx, setAllowed, false, owner, 1); err != nil || tag.RowsAffected() != 1 {
		t.Fatal("block CAS failed", err)
	}

	waiter := make(chan int32, 1)
	ctx, cancel := context.WithCancel(h.ctx)
	service := h.service(t, func(ctx context.Context, scope *database.Scope, event string) error {
		if event == "before authority" {
			return backend(ctx, h, scope, waiter)
		}

		return nil
	})
	replay := launch(func() (command.Result, error) { return service.Execute(ctx, request()) })
	defer func() {
		cancel()
		joined(t, replay)
	}()

	blocked(t, h, blockerPID, pid(t, waiter))
	if err := blocker.Commit(h.ctx); err != nil {
		t.Fatal(err)
	}
	got := join(t, replay)
	if !errors.Is(got.err, command.ErrAuthorityDenied) || got.result != (command.Result{}) ||
		h.ids.Load() != 1001 || h.count(t, "SELECT count(*) FROM trading_idempotency") != 1 {
		t.Fatalf("replay disclosed or changed the old result: %+v %v", got.result, got.err)
	}
}

func TestAccountCreationOrReplayHoldsAuthorityThroughTxEnd(t *testing.T) {
	for _, target := range []string{"complete", "before load"} {
		t.Run(target, func(t *testing.T) {
			h := setup(t)
			var old command.Result
			if target == "before load" {
				var err error
				old, err = h.service(t, nil).Execute(h.ctx, request())
				if err != nil {
					t.Fatal(err)
				}
			}

			gate, release := latch()
			ctx, cancel := context.WithCancel(h.ctx)
			creatorPID, controlPID := make(chan int32, 1), make(chan int32, 1)
			service := h.service(t, func(ctx context.Context, scope *database.Scope, event string) error {
				if event != target {
					return nil
				}

				if err := backend(ctx, h, scope, creatorPID); err != nil {
					return err
				}
				return waitGate(ctx, gate)
			})
			creator := launch(func() (command.Result, error) { return service.Execute(ctx, request()) })
			defer func() {
				cancel()
				release()
				joined(t, creator)
			}()

			first := pid(t, creatorPID)
			control := launch(func() (command.Result, error) {
				tx, err := h.other.Begin(ctx)
				if err != nil {
					return command.Result{}, err
				}
				defer func() { _ = tx.Rollback(context.Background()) }()

				var p int32
				if err := tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&p); err != nil {
					return command.Result{}, err
				}
				controlPID <- p
				touched, err := tx.Exec(ctx, setAllowed, false, owner, 1)
				if err != nil {
					return command.Result{}, err
				}
				if touched.RowsAffected() != 1 {
					return command.Result{}, errors.New("block CAS did not affect one row")
				}
				return command.Result{}, tx.Commit(ctx)
			})
			defer func() {
				cancel()
				release()
				joined(t, control)
			}()

			blocked(t, h, first, pid(t, controlPID))
			release()
			got := join(t, creator)
			if got.err != nil || got.result.ID == "" || (old.ID != "" && old != got.result) {
				t.Fatalf("creation/replay did not win with its lock: %+v %v", got.result, got.err)
			}
			if got := join(t, control); got.err != nil {
				t.Fatal(got.err)
			}

			if _, err := service.Execute(h.ctx, request()); !errors.Is(err, command.ErrAuthorityDenied) {
				t.Fatal("authority denial ignored after commit", err)
			}
		})
	}
}

func TestAccountCreationAuthorityUnavailable(t *testing.T) {
	for _, reason := range []string{"missing row", "missing function", "lock timeout"} {
		t.Run(reason, func(t *testing.T) {
			h := setup(t)
			switch reason {
			case "missing row":
				h.exec(t, "DELETE FROM auth_member_access WHERE member_id=$1", owner)
			case "missing function":
				h.exec(t, "DROP FUNCTION lock_trading_account_create_member(bigint, bigint)")
			case "lock timeout":
				tx, err := h.other.Begin(h.ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = tx.Rollback(context.Background()) }()
				if _, err := tx.Exec(h.ctx, setAllowed, false, owner, 1); err != nil {
					t.Fatal(err)
				}
			}

			service := h.service(t, func(ctx context.Context, scope *database.Scope, event string) error {
				if reason != "lock timeout" || event != "before authority" {
					return nil
				}

				_, err := scope.Exec(ctx, h.pool, "SET LOCAL lock_timeout='250ms'")
				return err
			})
			result, err := service.Execute(h.ctx, request())
			if !errors.Is(err, command.ErrAuthorityUnavailable) {
				t.Fatal("unknown authority did not fail closed", err)
			}
			if reason == "lock timeout" {
				var pg *pgconn.PgError
				if !errors.As(err, &pg) || pg.Code != "55P03" {
					t.Fatal("unexpected lock timeout classification", err)
				}
			}
			if result != (command.Result{}) || h.ids.Load() != 1000 {
				t.Fatal("failed authority invoked Account processing")
			}
			h.assertEmpty(t)
		})
	}
}

func TestAccountCreationAuthorityFunctionRole(t *testing.T) {
	h := setup(t)
	tx, err := h.pool.Begin(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := tx.Rollback(context.Background()); err != nil {
			t.Error("could not roll back ephemeral fixture role")
		}
	}()

	var schema string
	var canCreateRole bool
	if err := tx.QueryRow(h.ctx, `SELECT current_schema(), rolcreaterole OR rolsuper FROM pg_roles WHERE rolname=current_user`).Scan(&schema, &canCreateRole); err != nil {
		t.Fatal(err)
	}
	if !canCreateRole {
		t.Skip("privilege test needs a role that can create a transactional fixture role")
	}

	role := pgx.Identifier{schema + "_go"}.Sanitize()
	authSchema := pgx.Identifier{schema}.Sanitize()
	if _, err := tx.Exec(h.ctx, "CREATE ROLE "+role+" NOLOGIN; GRANT "+role+" TO CURRENT_USER; GRANT USAGE ON SCHEMA "+authSchema+" TO "+role); err != nil {
		t.Fatal("fixture role setup failed", err)
	}
	var defaultAccess bool
	if err := tx.QueryRow(h.ctx, `SELECT has_function_privilege($1,'lock_trading_account_create_member(bigint,bigint)','EXECUTE')`, schema+"_go").Scan(&defaultAccess); err != nil || defaultAccess {
		t.Fatal("default function permissions are open", err)
	}
	if _, err := tx.Exec(h.ctx, "GRANT EXECUTE ON FUNCTION lock_trading_account_create_member(bigint,bigint) TO "+role+"; SET LOCAL ROLE "+role); err != nil {
		t.Fatal("explicit function grant failed", err)
	}
	var allowed, directRead, directUpdate, directOtherWrites bool
	if err := tx.QueryRow(h.ctx, `SELECT lock_trading_account_create_member($1::bigint,1),
          has_any_column_privilege('auth_member_access','SELECT'),
          has_any_column_privilege('auth_member_access','UPDATE'),
          has_table_privilege('auth_member_access','INSERT,DELETE,TRUNCATE')`, owner).
		Scan(&allowed, &directRead, &directUpdate, &directOtherWrites); err != nil ||
		!allowed || directRead || directUpdate || directOtherWrites {
		t.Fatal("function access required direct Auth privileges", err)
	}
}
