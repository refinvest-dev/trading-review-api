package accountcreate_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/account/testsupport"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func TestAccountCreationRollbackAtEachWriteBoundary(t *testing.T) {
	for _, step := range []string{"claim", "insert", "before complete", "complete"} {
		for _, failure := range []string{"error", "cancel", "panic"} {
			t.Run(step+"/"+failure, func(t *testing.T) {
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

					switch failure {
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
					t.Fatal("checkpoint not reached or exposed result")
				}

				switch failure {
				case "panic":
					if recovered != cause {
						t.Fatal("panic not preserved")
					}
				case "cancel":
					if !errors.Is(err, context.Canceled) {
						t.Fatal(err)
					}
				default:
					if !errors.Is(err, cause) {
						t.Fatal(err)
					}
				}

				h.assertEmpty(t)
				// The original key is not stranded; a later bounded retry creates once.
				if _, err := h.service(t, nil).Execute(h.ctx, request()); err != nil {
					t.Fatal(err)
				}

				if h.count(t, "SELECT count(*) FROM trading_accounts") != 3 ||
					h.count(t, `SELECT count(*) FROM trading_account_controls c JOIN trading_accounts a
ON a.id=c.account_id AND a.owner_member_id=c.owner_member_id`) != 3 ||
					h.count(t, "SELECT count(*) FROM trading_idempotency WHERE resource_id IS NOT NULL") != 1 {
					t.Fatal("retry not atomic")
				}
			})
		}
	}
}

func TestAccountCreationReplayAndNamespace(t *testing.T) {
	h := setup(t)
	s := h.service(t, nil)
	c := request()
	first, err := s.Execute(h.ctx, c)
	if err != nil {
		t.Fatal(err)
	}

	h.exec(
		t,
		"UPDATE trading_accounts SET status='ARCHIVED',display_name='current metadata',version=3 WHERE id::text=$1",
		first.ID,
	)
	replay, err := s.Execute(h.ctx, c)
	if err != nil ||
		replay.ID != first.ID ||
		replay.Status != "ARCHIVED" ||
		replay.DisplayName != "current metadata" ||
		h.ids.Load() != 1001 {
		t.Fatal(replay, err)
	}

	changed := c
	changed.DisplayName = "different"
	if r, err := s.Execute(h.ctx, changed); !errors.Is(err, command.ErrConflict) || r != (command.Result{}) {
		t.Fatal(r, err)
	}

	second := c
	second.Key = "second-key"
	if r, err := s.Execute(h.ctx, second); err != nil || r.ID == first.ID {
		t.Fatal(r, err)
	}

	foreign := c
	foreign.OwnerID = "9007199254740994"
	if r, err := s.Execute(h.ctx, foreign); err != nil || r.ID == first.ID {
		t.Fatal(r, err)
	}
	// Another public operation's reservation is not this command's namespace.
	h.exec(t, `INSERT INTO trading_idempotency(owner_member_id,operation_id,request_key,payload_fingerprint,resource_id)
VALUES($1,'createTradingBook','other-op',repeat('a',64),202)`, owner)
	differentOp := c
	differentOp.Key = "other-op"
	if _, err := s.Execute(h.ctx, differentOp); err != nil {
		t.Fatal(err)
	}

	if h.count(t, "SELECT count(*) FROM trading_accounts") != 6 ||
		h.count(t, "SELECT count(*) FROM trading_idempotency") != 5 {
		t.Fatal("namespace collapsed")
	}
}

func TestAccountCreationCorruptMappingsDoNotCreate(t *testing.T) {
	for _, target := range []string{"NULL", "0", "-1", "999999", "202"} {
		t.Run(target, func(t *testing.T) {
			h := setup(t)
			// Trusted test constant only; request values never enter SQL text.
			h.exec(t, `INSERT INTO trading_idempotency VALUES($1,'createTradingAccount','request-1',
'f38b3f15a266ba192070f5f5bfe13fbace3bc8bb56f5ce213209ff293a174f72',`+target+`,now())`, owner)
			got, err := h.service(t, nil).Execute(h.ctx, request())
			if !errors.Is(err, command.ErrIntegrity) ||
				got != (command.Result{}) ||
				h.ids.Load() != 1000 ||
				h.count(t, "SELECT count(*) FROM trading_accounts") != 2 {
				t.Fatal(got, err)
			}
		})
	}
}

func TestAccountCreationDeletedReplayAndPurge(t *testing.T) {
	for _, mode := range []string{"pending", "failed", "tombstone", "purged"} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			s := h.service(t, nil)
			c := request()
			first, err := s.Execute(h.ctx, c)
			if err != nil {
				t.Fatal(err)
			}

			if mode == "pending" || mode == "failed" {
				status := "DELETION_PENDING"
				if mode == "failed" {
					status = "DELETION_FAILED"
				}

				h.exec(t, "UPDATE trading_accounts SET status=$2,deletion_generation=1 WHERE id::text=$1", first.ID, status)
			} else {
				h.exec(t, "INSERT INTO trading_deleted_resources VALUES($1,'TRADING_ACCOUNT',$2::text::bigint,1)", owner, first.ID)
				if mode == "purged" {
					h.exec(t, "DELETE FROM trading_accounts WHERE id::text=$1", first.ID)
				}
			}

			if result, err := s.Execute(h.ctx, c); !errors.Is(err, command.ErrDeleted) ||
				result != (command.Result{}) ||
				h.ids.Load() != 1001 {
				t.Fatal(result, err)
			}

			c.DisplayName = "changed payload"
			if _, err := s.Execute(h.ctx, c); !errors.Is(err, command.ErrDeleted) {
				t.Fatal("current Guard did not precede conflict", err)
			}
		})
	}
}

func TestAccountCreationCASAndSQLFailuresRollBack(t *testing.T) {
	t.Run("control insert failure", func(t *testing.T) {
		h := setup(t)
		h.exec(t, "ALTER TABLE trading_account_controls ADD CONSTRAINT fixture_control_check CHECK (account_id<>1001)")

		result, err := h.service(t, nil).Execute(h.ctx, request())
		var pg *pgconn.PgError
		if result != (command.Result{}) || !errors.As(err, &pg) || pg.ConstraintName != "fixture_control_check" {
			t.Fatalf("unexpected control insert result: %v, %v", result, err)
		}
		h.assertEmpty(t)
	})
	t.Run("complete zero", func(t *testing.T) {
		h := setup(t)
		s := h.service(t, func(ctx context.Context, scope *database.Scope, event string) error {
			if event != "before complete" {
				return nil
			}

			_, err := scope.Exec(ctx, h.pool, "UPDATE trading_idempotency SET resource_id=1 WHERE request_key='request-1'")
			return err
		})
		if _, err := s.Execute(h.ctx, request()); !errors.Is(err, command.ErrIntegrity) {
			t.Fatal(err)
		}

		h.assertEmpty(t)
	})
	t.Run("deferred commit failure", func(t *testing.T) {
		h := setup(t)
		s := h.service(t, func(ctx context.Context, scope *database.Scope, event string) error {
			if event != "complete" {
				return nil
			}

			_, err := scope.Exec(ctx, h.pool, "INSERT INTO deferred_checks(key,parent) VALUES('creation','absent')")
			return err
		})
		result, err := s.Execute(h.ctx, request())
		var pg *pgconn.PgError
		if !errors.As(err, &pg) ||
			pg.Code != "23503" ||
			result != (command.Result{}) ||
			errors.Is(err, database.ErrCommitUnknown) {
			t.Fatal("commit failure misclassified")
		}

		h.assertEmpty(t)
	})
	t.Run("missing member", func(t *testing.T) {
		h := setup(t)
		c := request()
		c.OwnerID = "12345"
		_, err := h.service(t, nil).Execute(h.ctx, c)
		if !errors.Is(err, command.ErrAuthorityUnavailable) || h.ids.Load() != 1000 {
			t.Fatal("missing authority did not stop creation", err)
		}

		err = h.runner.Run(h.ctx, func(ctx context.Context, scope *database.Scope) error {
			store := testsupport.NewStore(h.pool, scope)
			_, err := store.Claim(ctx, 12345, c.Key, "fixture")
			return err
		})
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "23503" {
			t.Fatal("Store did not retain the Member FK", err)
		}

		h.assertEmpty(t)
	})
	t.Run("duplicate id", func(t *testing.T) {
		h := setup(t)
		h.exec(
			t,
			"INSERT INTO trading_accounts(id,owner_member_id,venue,display_name,status,created_at,updated_at) VALUES(1001,$1,'BINANCE','collision','ACTIVE',now(),now())",
			owner,
		)
		_, err := h.service(t, nil).Execute(h.ctx, request())
		var pg *pgconn.PgError
		if !errors.As(err, &pg) ||
			pg.Code != "23505" ||
			h.count(t, "SELECT count(*) FROM trading_idempotency") != 0 {
			t.Fatal("unique failure left a claim")
		}
	})
}

func TestAccountCreationStoreRequiresLiveMatchingScope(t *testing.T) {
	h := setup(t)
	aggregate, _ := account.New(account.NewParams{
		ID:          1001,
		Owner:       ident.OwnerID(owner),
		Venue:       "BINANCE",
		DisplayName: "new",
	}, metadata)
	check := func(s *testsupport.Store, want error) {
		t.Helper()
		if err := s.LockOwnerAuthority(h.ctx, ident.OwnerID(owner), 1); !errors.Is(err, want) {
			t.Fatal(err)
		}

		if _, err := s.Lookup(h.ctx, ident.OwnerID(owner), "key"); !errors.Is(err, want) {
			t.Fatal(err)
		}

		if _, err := s.Claim(h.ctx, ident.OwnerID(owner), "key", "fp"); !errors.Is(err, want) {
			t.Fatal(err)
		}

		if _, err := s.LoadByID(h.ctx, ident.OwnerID(owner), 1001); !errors.Is(err, want) {
			t.Fatal(err)
		}

		if _, err := s.Insert(h.ctx, aggregate); !errors.Is(err, want) {
			t.Fatal(err)
		}

		if err := s.Complete(h.ctx, ident.OwnerID(owner), "key", 1001); !errors.Is(err, want) {
			t.Fatal(err)
		}
	}
	check(testsupport.NewStore(h.pool, nil), database.ErrNoTx)
	var retained *testsupport.Store
	if err := h.runner.Run(h.ctx, func(ctx context.Context, scope *database.Scope) error {
		retained = testsupport.NewStore(h.pool, scope)
		check(testsupport.NewStore(h.other, scope), database.ErrForeignPool)
		return h.runner.Run(ctx, func(context.Context, *database.Scope) error { return errors.New("nested callback ran") })
	}); !errors.Is(err, database.ErrNested) {
		t.Fatal(err)
	}

	check(retained, database.ErrClosed)
	h.assertEmpty(t)
	// Invalid persisted metadata is a restoration error, not an invalid create request.
	h.exec(
		t,
		"INSERT INTO trading_idempotency VALUES($1,'createTradingAccount','request-1',repeat('a',64),9223372036854775806,now())",
		owner,
	)
	h.exec(t, "UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=0 WHERE id=9223372036854775806")
	if _, err := h.service(t, nil).Execute(h.ctx, request()); !errors.Is(err, command.ErrIntegrity) {
		t.Fatal(err)
	}
}
