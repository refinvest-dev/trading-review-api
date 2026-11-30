package bookcreate_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

const updateAccess = "UPDATE auth_member_access SET allowed=$1,revision=revision+1 WHERE member_id=$2 AND revision=$3"

func TestBookMemberRevisionChangesAfterPreflight(t *testing.T) {
	for _, tc := range []struct {
		name     string
		reenable bool
		want     error
	}{
		{"blocked", false, command.ErrAuthorityDenied},
		{"re-enabled", true, command.ErrAuthorityUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := setup(t)
			checks := 0
			service := h.service(t, func(_ context.Context, _ *database.Scope, event string) error {
				if event == "before authority" {
					checks++
					if checks == 2 {
						h.exec(t, updateAccess, false, owner, 1)
						if tc.reenable {
							h.exec(t, updateAccess, true, owner, 2)
						}
					}
				}
				return nil
			})

			got, err := service.Execute(h.ctx, request())
			if !errors.Is(err, tc.want) || got != (command.Result{}) || checks != 2 || h.ids.Load() != 1001 {
				t.Fatalf("stale Member receipt accepted: %+v %v", got, err)
			}
			h.unchanged(t)
		})
	}
}

func TestBookMemberBlockWinsAgainstReplay(t *testing.T) {
	h := setup(t)
	if _, err := h.service(t, nil).Execute(h.ctx, request()); err != nil {
		t.Fatal(err)
	}
	blocker, err := h.other.Begin(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blocker.Rollback(context.Background()) }()

	var holder int32
	if err := blocker.QueryRow(h.ctx, "SELECT pg_backend_pid()").Scan(&holder); err != nil {
		t.Fatal(err)
	}
	if tag, err := blocker.Exec(h.ctx, updateAccess, false, owner, 1); err != nil || tag.RowsAffected() != 1 {
		t.Fatal("fixture Member update failed", err)
	}

	waiting := make(chan int32, 1)
	ctx, cancel := context.WithCancel(h.ctx)
	service := h.service(t, func(ctx context.Context, scope *database.Scope, event string) error {
		if event == "before authority" {
			return backend(ctx, h, scope, waiting)
		}
		return nil
	})
	replay := launch(func() (command.Result, error) { return service.Execute(ctx, request()) })
	defer func() {
		cancel()
		joined(t, replay)
	}()

	blocked(t, h, holder, pid(t, waiting))
	if err := blocker.Commit(h.ctx); err != nil {
		t.Fatal(err)
	}
	got := join(t, replay)
	if !errors.Is(got.err, command.ErrAuthorityDenied) || got.result != (command.Result{}) ||
		h.ids.Load() != 1001 || h.count(t, "SELECT count(*) FROM trading_idempotency") != 1 {
		t.Fatalf("replay disclosed or changed the old result: %+v", got)
	}
}

func TestBookCreationAndReplayHoldMemberLockUntilCommit(t *testing.T) {
	for _, target := range []string{"complete", "before replay"} {
		t.Run(target, func(t *testing.T) {
			h := setup(t)
			var original command.Result
			if target == "before replay" {
				var err error
				original, err = h.service(t, nil).Execute(h.ctx, request())
				if err != nil {
					t.Fatal(err)
				}
			}

			gate, release := latch()
			ctx, cancel := context.WithCancel(h.ctx)
			bookPID, memberPID := make(chan int32, 1), make(chan int32, 1)
			service := h.service(t, func(ctx context.Context, scope *database.Scope, event string) error {
				if event != target {
					return nil
				}
				if err := backend(ctx, h, scope, bookPID); err != nil {
					return err
				}
				return waitGate(ctx, gate)
			})
			bookTask := launch(func() (command.Result, error) { return service.Execute(ctx, request()) })
			defer func() {
				release()
				cancel()
				joined(t, bookTask)
			}()

			holder := pid(t, bookPID)
			memberTask := launch(func() (command.Result, error) {
				tx, err := h.other.Begin(ctx)
				if err != nil {
					return command.Result{}, err
				}
				defer func() { _ = tx.Rollback(context.Background()) }()
				var currentPID int32
				if err := tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&currentPID); err != nil {
					return command.Result{}, err
				}
				memberPID <- currentPID
				tag, err := tx.Exec(ctx, updateAccess, false, owner, 1)
				if err == nil && tag.RowsAffected() != 1 {
					err = errors.New("fixture Member update affected no row")
				}
				if err != nil {
					return command.Result{}, err
				}
				return command.Result{}, tx.Commit(ctx)
			})
			defer func() {
				release()
				cancel()
				joined(t, memberTask)
			}()

			blocked(t, h, holder, pid(t, memberPID))
			release()
			got := join(t, bookTask)
			if got.err != nil || got.result.ID != "1001" || (original.ID != "" && got.result != original) {
				t.Fatalf("Book transaction lost its approved result: %+v", got)
			}
			if got := join(t, memberTask); got.err != nil {
				t.Fatal(got.err)
			}
			if got, err := service.Execute(h.ctx, request()); !errors.Is(err, command.ErrAuthorityDenied) || got != (command.Result{}) {
				t.Fatal("revoked Member still replayed", err)
			}
		})
	}
}

func TestBookMemberUnavailableDoesNotReachStorage(t *testing.T) {
	for _, reason := range []string{"missing row", "missing function", "lock timeout"} {
		t.Run(reason, func(t *testing.T) {
			h := setup(t)
			switch reason {
			case "missing row":
				h.exec(t, "DELETE FROM auth_member_access WHERE member_id=$1", owner)
			case "missing function":
				h.exec(t, "DROP FUNCTION lock_trading_book_create_member(bigint,bigint)")
			case "lock timeout":
				tx, err := h.other.Begin(h.ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = tx.Rollback(context.Background()) }()
				if _, err := tx.Exec(h.ctx, updateAccess, false, owner, 1); err != nil {
					t.Fatal(err)
				}
			}

			service := h.service(t, func(ctx context.Context, scope *database.Scope, event string) error {
				if reason == "lock timeout" && event == "before authority" {
					_, err := scope.Exec(ctx, h.pool, "SET LOCAL lock_timeout='250ms'")
					return err
				}
				return nil
			})
			got, err := service.Execute(h.ctx, request())
			if !errors.Is(err, command.ErrAuthorityUnavailable) || got != (command.Result{}) || h.ids.Load() != 1000 {
				t.Fatalf("unknown Member authority allowed work: %+v %v", got, err)
			}
			if reason == "lock timeout" {
				var pg *pgconn.PgError
				if !errors.As(err, &pg) || pg.Code != "55P03" {
					t.Fatal("expected PostgreSQL lock timeout", err)
				}
			}
			h.unchanged(t)
		})
	}
}

func TestBookMemberFenceAcceptsOnlyExplicitFunctionGrant(t *testing.T) {
	h := setup(t)
	tx, err := h.pool.Begin(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := tx.Rollback(context.Background()); err != nil {
			t.Error("fixture role rollback failed")
		}
	}()
	var schema string
	var canCreateRole bool
	if err := tx.QueryRow(h.ctx, `SELECT current_schema(), rolcreaterole OR rolsuper FROM pg_roles WHERE rolname=current_user`).Scan(&schema, &canCreateRole); err != nil {
		t.Fatal(err)
	}
	if !canCreateRole {
		t.Skip("fixture role test needs CREATE ROLE on the integration database")
	}

	role := pgx.Identifier{schema + "_book"}.Sanitize()
	grant := "CREATE ROLE " + role + " NOLOGIN; GRANT " + role + " TO CURRENT_USER; GRANT USAGE ON SCHEMA " + pgx.Identifier{schema}.Sanitize() + " TO " + role
	if _, err := tx.Exec(h.ctx, grant); err != nil {
		t.Fatal(err)
	}
	var publicAccess bool
	if err := tx.QueryRow(h.ctx, `SELECT has_function_privilege($1,'lock_trading_book_create_member(bigint,bigint)','EXECUTE')`, schema+"_book").Scan(&publicAccess); err != nil || publicAccess {
		t.Fatal("Book fence exposed to an ungranted role", err)
	}
	if _, err := tx.Exec(h.ctx, "GRANT EXECUTE ON FUNCTION lock_trading_book_create_member(bigint,bigint) TO "+role+"; SET LOCAL ROLE "+role); err != nil {
		t.Fatal(err)
	}
	var approved, directRead, directWrite bool
	err = tx.QueryRow(h.ctx, `SELECT lock_trading_book_create_member($1,1), has_any_column_privilege('auth_member_access','SELECT'),
        has_any_column_privilege('auth_member_access','UPDATE') OR has_table_privilege('auth_member_access','INSERT,DELETE,TRUNCATE')`, owner).
		Scan(&approved, &directRead, &directWrite)
	if err != nil || !approved || directRead || directWrite {
		t.Fatal("Book fence did not preserve the Auth table boundary", err)
	}
}
