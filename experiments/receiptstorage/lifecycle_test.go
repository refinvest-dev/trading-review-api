package receiptstorage_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func TestCompositeFKAndDecisionChecksRollbackWholeTransaction(t *testing.T) {
	cases := []struct {
		name  string
		query string
		code  string
	}{
		{"owner", "INSERT INTO rs_lookup VALUES(2,8,'requestTradingReprocessing','bad','inc-a')", "23503"},
		{"operation", "INSERT INTO rs_lookup VALUES(2,7,'cancelTradingReprocessing','bad','inc-a')", "23503"},
		{"missing-parent", "INSERT INTO rs_diagnostic VALUES('missing','bad','synthetic')", "23503"},
		{"parent-restrict", "DELETE FROM rs_slot WHERE incarnation='inc-a'", "23503"},
		{"no-run-with-reference", "UPDATE rs_ledger SET decision='NO_RUN' WHERE incarnation='inc-a'", "23514"},
		{"accepted-without-reference", "UPDATE rs_ledger SET run_ref=NULL WHERE incarnation='inc-a'", "23514"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := setup(t)
			admitted(t, h, "inc-a")
			err := h.run(func(ctx context.Context, s store) error {
				if _, err := s.scope.Exec(ctx, s.pool, "INSERT INTO rs_work VALUES('must-rollback','inc-a',txid_current())"); err != nil {
					return err
				}

				_, err := s.scope.Exec(ctx, s.pool, tc.query)
				return err
			})
			var pgerr *pgconn.PgError
			if !errors.As(err, &pgerr) || pgerr.Code != tc.code {
				t.Fatalf("expected constraint %s, got %v", tc.code, err)
			}

			liveSnapshot(t, h)
		})
	}
}

func TestRetirementErrorCancellationAndPanicRollbackEveryWrite(t *testing.T) {
	for _, failure := range []string{"error", "cancel", "panic"} {
		for _, phase := range []string{"payload", "cas", "marker"} {
			t.Run(failure+"/"+phase, func(t *testing.T) {
				h := setup(t)
				admitted(t, h, "inc-a")
				ctx, cancel := context.WithCancel(h.ctx)
				defer cancel()

				injected := stepError(phase)
				token := &struct{ phase string }{phase}
				var gotPanic any
				var err error
				func() {
					defer func() { gotPanic = recover() }()

					err = h.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
						return h.bind(scope).retire(ctx, h.key, "inc-a", 1, func(step string) error {
							if step != phase {
								return nil
							}

							switch failure {
							case "error":
								return injected
							case "cancel":
								cancel()
								return nil
							case "panic":
								panic(token)
							}

							return nil
						})
					})
				}()
				if failure == "panic" {
					if gotPanic != token {
						t.Fatalf("original panic not preserved: %v", gotPanic)
					}
				} else {
					if gotPanic != nil {
						t.Fatal("unexpected panic")
					}

					want := injected
					if failure == "cancel" {
						want = context.Canceled
					}

					requireError(t, err, want)
				}

				liveSnapshot(t, h)
			})
		}
	}
}

func TestRetirementCASZeroRollsBackPriorPayloadDeletion(t *testing.T) {
	h := setup(t)
	admitted(t, h, "inc-a")
	requireError(
		t,
		h.run(func(ctx context.Context, s store) error { return s.retire(ctx, h.key, "inc-a", 9, nil) }),
		errStale,
	)
	liveSnapshot(t, h)
}

func TestRetirementKeepsReservationAndCommitsMarkerInSameTx(t *testing.T) {
	h := setup(t)
	admitted(t, h, "inc-a")
	mustRun(t, h, func(ctx context.Context, s store) error { return s.retire(ctx, h.key, "inc-a", 1, nil) })
	equal(t, h, 0, "SELECT count(*) FROM rs_ledger")
	equal(t, h, 0, "SELECT count(*) FROM rs_diagnostic")
	equal(t, h, 1, "SELECT count(*) FROM rs_lookup")
	equal(t, h, 1, "SELECT count(*) FROM rs_binding WHERE mode='BLOCK_ONLY'")
	equal(
		t,
		h,
		1,
		"SELECT count(*) FROM rs_slot s JOIN rs_work w ON w.incarnation=s.incarnation WHERE s.mode='BLOCKED' AND s.version=2 AND s.txid=w.txid",
	)
	requireError(
		t,
		h.run(func(ctx context.Context, s store) error {
			_, err := s.admit(ctx, 1, h.key, "inc-b")
			return err
		}),
		errBlocked,
	)
	equal(t, h, 1, "SELECT count(*) FROM rs_slot")
}

func TestReleaseNeedsAllCurrentControlsClockAndPayloadAbsence(t *testing.T) {
	cases := []struct {
		name, change string
		want         error
	}{
		{"pending", "UPDATE rs_control SET state='PENDING'", errNotEligible},
		{"failed", "UPDATE rs_control SET state='FAILED'", errNotEligible},
		{"anchor-unknown", "UPDATE rs_control SET eligible_at=NULL", errNotEligible},
		{"future-anchor", "UPDATE rs_control SET eligible_at=clock_timestamp()+interval '1 day'", errNotEligible},
		{"stale-revision", "UPDATE rs_control SET revision=2", errNotEligible},
		{"late-diagnostic", "INSERT INTO rs_diagnostic VALUES('inc-a','late','synthetic')", errNotEligible},
		{
			"another-pending-control",
			`INSERT INTO rs_control VALUES('other','PENDING',1,clock_timestamp()-interval '1 day');
   INSERT INTO rs_binding VALUES('inc-a','other',1,'BLOCK_ONLY')`,
			errNotEligible,
		},
		{"missing-binding", "DELETE FROM rs_binding", errBound},
		{
			"bounded-controls",
			`INSERT INTO rs_control SELECT 'extra-'||n,'COMPLETED',1,clock_timestamp()-interval '1 day' FROM generate_series(1,8) n;
   INSERT INTO rs_binding SELECT 'inc-a','extra-'||n,1,'BLOCK_ONLY' FROM generate_series(1,8) n`,
			errBound,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := setup(t)
			admitted(t, h, "inc-a")
			mustRun(t, h, func(ctx context.Context, s store) error { return s.retire(ctx, h.key, "inc-a", 1, nil) })
			if _, err := h.pool.Exec(h.ctx, tc.change); err != nil {
				t.Fatal(err)
			}

			requireError(
				t,
				h.run(func(ctx context.Context, s store) error { return s.release(ctx, h.key, "inc-a", 2, nil) }),
				tc.want,
			)
			equal(t, h, 1, "SELECT count(*) FROM rs_slot WHERE mode='BLOCKED' AND version=2")
			equal(t, h, 1, "SELECT count(*) FROM rs_lookup")
			equal(t, h, 0, "SELECT count(*) FROM rs_work WHERE id='release:inc-a'")
		})
	}
}

func TestReleaseFailureAndCASZeroRestoreAliases(t *testing.T) {
	for _, phase := range []string{"aliases", "slot", "marker", "cas-zero"} {
		t.Run(phase, func(t *testing.T) {
			h := setup(t)
			admitted(t, h, "inc-a")
			mustRun(t, h, func(ctx context.Context, s store) error { return s.retire(ctx, h.key, "inc-a", 1, nil) })
			injected := stepError(phase)
			expected := int64(2)
			want := injected
			if phase == "cas-zero" {
				expected = 1
				want = errStale
			}

			err := h.run(func(ctx context.Context, s store) error {
				return s.release(ctx, h.key, "inc-a", expected, func(step string) error {
					if step == phase {
						return injected
					}

					return nil
				})
			})
			requireError(t, err, want)
			equal(t, h, 1, "SELECT count(*) FROM rs_slot WHERE mode='BLOCKED' AND version=2")
			equal(t, h, 1, "SELECT count(*) FROM rs_lookup")
			equal(t, h, 1, "SELECT count(*) FROM rs_binding")
			equal(t, h, 0, "SELECT count(*) FROM rs_work WHERE id='release:inc-a'")
		})
	}
}

func TestOldIncarnationCannotChangeReusedNamespaceWithSameVersion(t *testing.T) {
	for _, oldRelease := range []bool{false, true} {
		name := "stale-retirement"
		if oldRelease {
			name = "stale-release"
		}

		t.Run(name, func(t *testing.T) {
			h := setup(t)
			admitted(t, h, "inc-a")
			mustRun(t, h, func(ctx context.Context, s store) error { return s.retire(ctx, h.key, "inc-a", 1, nil) })
			mustRun(t, h, func(ctx context.Context, s store) error { return s.release(ctx, h.key, "inc-a", 2, nil) })
			equal(t, h, 0, "SELECT count(*) FROM rs_slot")
			equal(t, h, 1, "SELECT count(*) FROM rs_work WHERE id='release:inc-a'") // No slot FK/cascade.
			admitted(t, h, "inc-b")
			if oldRelease {
				mustRun(t, h, func(ctx context.Context, s store) error { return s.retire(ctx, h.key, "inc-b", 1, nil) })
			}

			err := h.run(func(ctx context.Context, s store) error {
				if oldRelease {
					return s.release(ctx, h.key, "inc-a", 2, nil)
				}

				return s.retire(ctx, h.key, "inc-a", 1, nil)
			})
			requireError(t, err, errStale)
			version := int64(1)
			if oldRelease {
				version = 2
			}

			equal(t, h, 1, "SELECT count(*) FROM rs_slot WHERE incarnation='inc-b' AND version=$1", version)
			equal(t, h, 1, "SELECT count(*) FROM rs_lookup WHERE incarnation='inc-b'")
		})
	}
}
