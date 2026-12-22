package bookcreate_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	bookcreation "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book/testsupport"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
)

func TestBookModuleUsesDurableIDAndStoredMetadata(t *testing.T) {
	h := setup(t)
	generator, err := identity.NewSnowflake(h.pool, h.runner, 24, time.Second)
	if err != nil {
		t.Fatal(err)
	}

	allocations, checks := 0, 0
	options := bookcreation.CreationOptions{
		NextID: func(ctx context.Context) (int64, error) {
			allocations++
			return generator.Next(ctx)
		},
		Now: func() time.Time { return metadata.Add(789 * time.Nanosecond) },
		AuthorizeOwner: func(_ context.Context, o string) (int64, error) {
			checks++
			if o != request().OwnerID {
				return 0, errors.New("unexpected fixture owner")
			}

			return 1, nil
		},
	}
	create, err := bookcreation.NewCreator(h.pool, h.runner, options)
	if err != nil {
		t.Fatal(err)
	}

	created, err := create(h.ctx, request())
	if err != nil {
		t.Fatal(err)
	}

	h.exec(
		t,
		"UPDATE trading_books SET display_name='current metadata',version=3,latest_ledger_revision_id='12345678-1234-4234-8234-123456789abc' WHERE id::text=$1",
		created.ID,
	)
	replay, err := create(h.ctx, request())
	if err != nil {
		t.Fatal(err)
	}

	if created.ID != replay.ID ||
		replay.DisplayName != "current metadata" ||
		allocations != 1 ||
		checks != 2 ||
		replay.AccountID != request().AccountID ||
		replay.Status != "ACTIVE" {
		t.Fatal(created, replay)
	}

	var stored time.Time
	if err := h.pool.QueryRow(h.ctx, "SELECT created_at FROM trading_books WHERE id::text=$1", created.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}

	if !created.CreatedAt.Equal(stored) ||
		created.CreatedAt != replay.CreatedAt ||
		created.CreatedAt.Nanosecond()%1000 != 0 {
		t.Fatal("metadata changed on replay")
	}

	if h.count(t, "SELECT count(*) FROM trading_books") != 3 ||
		h.count(t, "SELECT count(*) FROM trading_idempotency WHERE resource_id IS NOT NULL") != 1 ||
		h.count(t, "SELECT count(*) FROM trading_accounts") != 3 {
		t.Fatal("unexpected side effects")
	}

	denied := errors.New("fixture authority denied")
	options.AuthorizeOwner = func(context.Context, string) (int64, error) { return 0, denied }
	blocked, _ := bookcreation.NewCreator(h.pool, h.runner, options)
	if r, err := blocked(h.ctx, request()); !errors.Is(err, denied) ||
		r != (command.Result{}) ||
		allocations != 1 {
		t.Fatal("authority bypassed")
	}

	options.AuthorizeOwner = nil
	if _, err := bookcreation.NewCreator(h.pool, h.runner, options); !errors.Is(err, command.ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestBookParentGuardsAndTimezone(t *testing.T) {
	for _, mode := range []string{
		"foreign",
		"absent",
		"archived",
		"pending",
		"tombstone",
		"purged",
		"invalid zone",
		"corrupt parent",
	} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			cmd := request()
			want := command.ErrDeleted

			switch mode {
			case "foreign":
				cmd.AccountID = "202"
				want = command.ErrNotFound
			case "absent":
				cmd.AccountID = "9999"
				want = command.ErrNotFound
			case "archived":
				h.exec(t, "UPDATE trading_accounts SET status='ARCHIVED' WHERE id=$1", parentID)
			case "pending":
				h.exec(t, "UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1 WHERE id=$1", parentID)
			case "tombstone", "purged":
				h.exec(t, "INSERT INTO trading_deleted_resources VALUES($1,'TRADING_ACCOUNT',$2,1)", owner, parentID)
				if mode == "purged" {
					h.exec(t, "DELETE FROM trading_accounts WHERE id=$1", parentID)
				}
			case "invalid zone":
				cmd.ReviewTimezone = "Local"
				want = command.ErrInvalidTimezone
			case "corrupt parent":
				h.exec(t, "UPDATE trading_accounts SET status='DELETION_PENDING' WHERE id=$1", parentID)
				want = command.ErrIntegrity
			}

			result, err := h.service(t, nil).Execute(h.ctx, cmd)
			if !errors.Is(err, want) ||
				result != (command.Result{}) ||
				h.ids.Load() != 1000 ||
				h.count(t, "SELECT count(*) FROM trading_books") != 2 ||
				h.count(t, "SELECT count(*) FROM trading_idempotency") != 0 {
				t.Fatal(result, err)
			}
		})
	}
}

func TestBookReplayScopeAndCorruptMapping(t *testing.T) {
	for _, mode := range []string{
		"NULL",
		"0",
		"-1",
		"9999",
		"302",
		"9223372036854775807",
		"archived",
		"deleted",
		"purged",
		"parent blocked",
		"payload changed",
		"wrong zone",
	} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			s := h.service(t, nil)
			cmd := request()
			if mode == "NULL" ||
				mode == "0" ||
				mode == "-1" ||
				mode == "9999" ||
				mode == "302" ||
				mode == "9223372036854775807" {
				h.exec(
					t,
					`INSERT INTO trading_idempotency VALUES($1,'createTradingBook','request-1','e28915c2d7f4e675f0f24e13607f3c219ad4fa6be58aa1485643bbde9c4e1308',`+mode+`,now())`,
					owner,
				)
				if r, err := s.Execute(h.ctx, cmd); !errors.Is(err, command.ErrIntegrity) ||
					r != (command.Result{}) ||
					h.ids.Load() != 1000 {
					t.Fatal(r, err)
				}

				return
			}

			created, err := s.Execute(h.ctx, cmd)
			if err != nil {
				t.Fatal(err)
			}

			want := command.ErrDeleted

			switch mode {
			case "archived":
				h.exec(t, "UPDATE trading_books SET status='ARCHIVED' WHERE id::text=$1", created.ID)
			case "deleted":
				h.exec(t, "UPDATE trading_books SET status='DELETION_PENDING',deletion_generation=1 WHERE id::text=$1", created.ID)
			case "purged":
				h.exec(t, "INSERT INTO trading_deleted_resources VALUES($1,'TRADING_BOOK',$2::text::bigint,1)", owner, created.ID)
				h.exec(t, "DELETE FROM trading_books WHERE id::text=$1", created.ID)
			case "parent blocked":
				h.exec(t, "UPDATE trading_accounts SET status='ARCHIVED' WHERE id=$1", parentID)
				cmd.DisplayName = "different"
			case "wrong zone":
				h.exec(t, "UPDATE trading_books SET review_timezone='UTC' WHERE id::text=$1", created.ID)
				want = command.ErrIntegrity
			case "payload changed":
				cmd.ReviewTimezone = "UTC"
				want = command.ErrConflict
			}

			if r, err := s.Execute(h.ctx, cmd); !errors.Is(err, want) ||
				r != (command.Result{}) ||
				h.ids.Load() != 1001 {
				t.Fatal(r, err)
			}
		})
	}
}

func TestBookNamespaceAndFinalParentRecheck(t *testing.T) {
	h := setup(t)
	s := h.service(t, nil)
	cmd := request()
	first, err := s.Execute(h.ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}

	otherParent := cmd
	otherParent.AccountID = "9223372036854775806"
	if _, err := s.Execute(h.ctx, otherParent); !errors.Is(err, command.ErrConflict) {
		t.Fatal("namespace partitioned by parent", err)
	}

	otherKey := cmd
	otherKey.Key = "another"
	if r, err := s.Execute(h.ctx, otherKey); err != nil || r.ID == first.ID {
		t.Fatal(r, err)
	}

	otherOwner := cmd
	otherOwner.OwnerID = "9007199254740994"
	otherOwner.AccountID = "202"
	if _, err := s.Execute(h.ctx, otherOwner); err != nil {
		t.Fatal(err)
	}

	h.exec(t, "INSERT INTO trading_idempotency VALUES($1,'createTradingAccount','other-op',repeat('a',64),1,now())", owner)
	otherOp := cmd
	otherOp.Key = "other-op"
	if _, err := s.Execute(h.ctx, otherOp); err != nil {
		t.Fatal(err)
	}

	if h.count(t, "SELECT count(*) FROM trading_books") != 6 ||
		h.count(t, "SELECT count(*) FROM trading_idempotency") != 5 {
		t.Fatal("namespace convergence failed")
	}
	// A separate committed writer runs during ID allocation, after the preflight has released its Tx.
	create, _ := bookcreation.NewCreator(h.pool, h.runner, bookcreation.CreationOptions{
		NextID: func(ctx context.Context) (int64, error) {
			_, err := h.other.Exec(ctx, "UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1 WHERE id=$1", parentID)
			return h.ids.Add(1), err
		},
		Now:            func() time.Time { return metadata },
		AuthorizeOwner: func(context.Context, string) (int64, error) { return 1, nil },
	})
	fresh := cmd
	fresh.Key = "after-preflight"
	if r, err := create(h.ctx, fresh); !errors.Is(err, command.ErrDeleted) || r != (command.Result{}) {
		t.Fatal(r, err)
	}

	if h.count(t, "SELECT count(*) FROM trading_idempotency WHERE request_key='after-preflight'") != 0 ||
		h.count(t, "SELECT count(*) FROM trading_books") != 6 {
		t.Fatal("preflight state reused")
	}
}

func TestBookWriteFailuresAreAtomic(t *testing.T) {
	for _, step := range []string{"claim", "insert", "before complete", "complete"} {
		for _, kind := range []string{"error", "cancel", "panic"} {
			t.Run(step+"/"+kind, func(t *testing.T) {
				h := setup(t)
				cause := errors.New("synthetic write failure")
				ctx, cancel := context.WithCancel(h.ctx)
				defer cancel()

				fired := false
				s := h.service(t, func(_ context.Context, _ *database.Scope, event string) error {
					if event != step {
						return nil
					}

					fired = true

					switch kind {
					case "cancel":
						cancel()
						return context.Canceled
					case "panic":
						panic(cause)
					default:
						return cause
					}
				})
				var result command.Result
				var err error
				var recovered any
				func() {
					defer func() { recovered = recover() }()

					result, err = s.Execute(ctx, request())
				}()
				if !fired || result != (command.Result{}) {
					t.Fatal("checkpoint not reached or exposed success")
				}

				if kind == "panic" {
					if recovered != cause {
						t.Fatal("panic lost")
					}
				} else if kind == "cancel" {
					if !errors.Is(err, context.Canceled) {
						t.Fatal(err)
					}
				} else if !errors.Is(err, cause) {
					t.Fatal(err)
				}

				h.unchanged(t)
				if _, err := h.service(t, nil).Execute(h.ctx, request()); err != nil {
					t.Fatal(err)
				}
			})
		}
	}

	for _, mode := range []string{"zero complete", "commit FK", "duplicate ID"} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			if mode == "duplicate ID" {
				h.exec(
					t,
					`INSERT INTO trading_books(id,account_id,owner_member_id,venue,display_name,product_family,position_mode,settlement_asset,review_timezone,status,created_at,updated_at)
VALUES(1001,$1,$2,'BINANCE','collision','LINEAR_PERPETUAL','ONE_WAY','USDT','UTC','ACTIVE',now(),now())`,
					parentID,
					owner,
				)
			}

			s := h.service(t, func(ctx context.Context, scope *database.Scope, event string) error {
				if mode == "zero complete" && event == "before complete" {
					_, err := scope.Exec(ctx, h.pool, "UPDATE trading_idempotency SET resource_id=1 WHERE request_key='request-1'")
					return err
				}
				if mode == "commit FK" && event == "complete" {
					_, err := scope.Exec(ctx, h.pool, "INSERT INTO deferred_checks(key,parent) VALUES('book','missing')")
					return err
				}

				return nil
			})
			r, err := s.Execute(h.ctx, request())
			if r != (command.Result{}) {
				t.Fatal("failed commit returned success")
			}

			if mode == "zero complete" {
				if !errors.Is(err, command.ErrIntegrity) {
					t.Fatal(err)
				}
			} else {
				var pg *pgconn.PgError
				if !errors.As(err, &pg) ||
					(mode == "commit FK" &&
						pg.Code != "23503") ||
					(mode == "duplicate ID" &&
						pg.Code != "23505") {
					t.Fatal("SQL failure not preserved")
				}
			}

			if h.count(t, "SELECT count(*) FROM trading_idempotency") != 0 {
				t.Fatal("claim survived SQL failure")
			}

			if mode != "duplicate ID" {
				h.unchanged(t)
			}
		})
	}
}

func TestBookStoreRejectsInvalidScopes(t *testing.T) {
	h := setup(t)
	check := func(s *testsupport.Store, want error) {
		t.Helper()
		if _, err := s.Lookup(h.ctx, ident.OwnerID(owner), "key"); !errors.Is(err, want) {
			t.Fatal(err)
		}

		if _, err := s.Claim(h.ctx, ident.OwnerID(owner), "key", "fp"); !errors.Is(err, want) {
			t.Fatal(err)
		}

		if _, err := s.LoadParentByID(h.ctx, ident.OwnerID(owner), ident.AccountID(parentID)); !errors.Is(err, want) {
			t.Fatal(err)
		}

		if _, err := s.LoadReplayByID(h.ctx, ident.OwnerID(owner), 1); !errors.Is(err, want) {
			t.Fatal(err)
		}

		if _, err := s.Insert(h.ctx, nil); !errors.Is(err, want) {
			t.Fatal(err)
		}

		if err := s.Complete(h.ctx, ident.OwnerID(owner), "key", 1); !errors.Is(err, want) {
			t.Fatal(err)
		}
	}
	check(testsupport.NewStore(h.pool, nil), database.ErrNoTx)
	var retained *testsupport.Store
	err := h.runner.Run(h.ctx, func(ctx context.Context, scope *database.Scope) error {
		retained = testsupport.NewStore(h.pool, scope)
		check(testsupport.NewStore(h.other, scope), database.ErrForeignPool)
		return h.runner.Run(ctx, func(context.Context, *database.Scope) error {
			t.Error("nested callback ran")
			return nil
		})
	})
	if !errors.Is(err, database.ErrNested) {
		t.Fatal(err)
	}

	check(retained, database.ErrClosed)
	h.unchanged(t)
}

func TestBookInsertChecksCurrentParentWithoutApplication(t *testing.T) {
	h := setup(t)
	parent, _ := account.New(account.NewParams{
		ID:          ident.AccountID(parentID),
		Owner:       ident.OwnerID(owner),
		Venue:       "BINANCE",
		DisplayName: "parent",
	}, metadata)
	child, err := book.New(
		parent,
		book.NewParams{
			ID:              1001,
			DisplayName:     "new",
			ProductFamily:   "LINEAR_PERPETUAL",
			PositionMode:    "ONE_WAY",
			SettlementAsset: "USDT",
			ReviewTimezone:  "UTC",
		},
		metadata,
	)
	if err != nil {
		t.Fatal(err)
	}

	h.exec(t, "UPDATE trading_accounts SET status='ARCHIVED' WHERE id=$1", parentID)
	err = h.runner.Run(h.ctx, func(ctx context.Context, scope *database.Scope) error {
		_, err := testsupport.NewStore(h.pool, scope).Insert(ctx, child)
		return err
	})
	if !errors.Is(err, command.ErrDeleted) {
		t.Fatal("stale parent snapshot authorized insertion", err)
	}

	h.unchanged(t)
}
