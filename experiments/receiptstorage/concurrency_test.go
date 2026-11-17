package receiptstorage_test

import (
	"context"
	"testing"
)

func TestNamespaceFenceSeparatesReplayFromHashCollision(t *testing.T) {
	for _, collision := range []bool{false, true} {
		name := "same-key"
		if collision {
			name = "different-tags-same-lock"
		}

		t.Run(name, func(t *testing.T) {
			h := setup(t)
			release, unlock := gate()
			defer unlock()

			entered := make(chan struct{})
			first := start(t, h, func(ctx context.Context, s store) error {
				if _, err := s.admit(ctx, 1, h.key, "inc-a"); err != nil {
					return err
				}

				close(entered)
				return hold(ctx, release)
			})
			ready(t, h, entered)
			// This is intentionally NOT treated as rollback/non-admission proof.
			equal(t, h, 0, "SELECT count(*) FROM rs_lookup")
			secondKey := h.key
			if collision {
				secondKey.tag = "synthetic-key-b"
			}

			tried := make(chan bool, 1)
			var observed string
			second := start(
				t,
				h,
				func(ctx context.Context, s store) error {
					if err := s.profile(ctx, 1, "SHARE"); err != nil {
						return err
					}

					var acquired bool
					if err := s.scope.Scan(ctx, s.pool, "SELECT pg_try_advisory_xact_lock($1)", []any{secondKey.fence}, &acquired); err != nil {
						return err
					}

					tried <- acquired
					var err error
					observed, err = s.admit(ctx, 1, secondKey, "inc-b")
					return err
				},
			)

			select {
			case acquired := <-tried:
				if acquired {
					t.Fatal("contended advisory lock was acquired")
				}
			case <-h.ctx.Done():
				t.Fatal("try-lock barrier timed out")
			}

			blockedBy(t, h, second, first)
			unlock()
			if err := finish(t, h, first); err != nil {
				t.Fatal(err)
			}

			if err := finish(t, h, second); err != nil {
				t.Fatal(err)
			}

			want, wantInc := int64(1), "inc-a"
			if collision {
				want, wantInc = 2, "inc-b"
			}

			if observed != wantInc {
				t.Fatalf("lookup mapped to %q, want %q", observed, wantInc)
			}

			for _, table := range []string{"rs_slot", "rs_lookup", "rs_ledger"} {
				equal(t, h, want, "SELECT count(*) FROM "+table)
			}

			equal(t, h, 0, "SELECT count(*) FROM rs_slot s JOIN rs_ledger l USING(incarnation) WHERE s.txid<>l.txid")
		})
	}
}

func TestProfileShareBlocksNonKeyRotationButKeyShareDoesNot(t *testing.T) {
	for _, lock := range []string{"SHARE", "KEY SHARE"} {
		t.Run(lock, func(t *testing.T) {
			h := setup(t)
			release, unlock := gate()
			defer unlock()

			entered := make(chan struct{})
			first := start(t, h, func(ctx context.Context, s store) error {
				if err := s.profile(ctx, 1, lock); err != nil {
					return err
				}

				close(entered)
				return hold(ctx, release)
			})
			ready(t, h, entered)
			update := start(t, h, func(ctx context.Context, s store) error {
				_, err := s.scope.Exec(ctx, s.pool, "UPDATE rs_profile SET epoch=2,mode='MAINTENANCE',version=version+1 WHERE id=1")
				return err
			})
			if lock == "SHARE" {
				blockedBy(t, h, update, first)
				unlock()
				if err := finish(t, h, first); err != nil {
					t.Fatal(err)
				}

				if err := finish(t, h, update); err != nil {
					t.Fatal(err)
				}
			} else {
				// Actual commit while the KEY SHARE reader remains held is the contrast.
				if err := finish(t, h, update); err != nil {
					t.Fatal(err)
				}

				equal(t, h, 2, "SELECT epoch FROM rs_profile WHERE id=1")
				unlock()
				if err := finish(t, h, first); err != nil {
					t.Fatal(err)
				}
			}

			equal(t, h, 2, "SELECT epoch FROM rs_profile WHERE id=1")
		})
	}
}

func TestStaleEpochAndMaintenanceRejectBeforeNamespace(t *testing.T) {
	for _, maintenance := range []bool{false, true} {
		name := "stale-epoch"
		if maintenance {
			name = "maintenance"
		}

		t.Run(name, func(t *testing.T) {
			h := setup(t)
			mode := "ACTIVE"
			expected := int64(1)
			want := errStaleProfile
			if maintenance {
				mode, expected, want = "MAINTENANCE", 2, errMaintenance
			}

			if _, err := h.pool.Exec(h.ctx, "UPDATE rs_profile SET epoch=2,mode=$1,version=2", mode); err != nil {
				t.Fatal(err)
			}

			release, unlock := gate()
			defer unlock()

			entered := make(chan struct{})
			holder := start(t, h, func(ctx context.Context, s store) error {
				if _, err := s.scope.Exec(ctx, s.pool, "SELECT pg_advisory_xact_lock($1)", h.key.fence); err != nil {
					return err
				}

				close(entered)
				return hold(ctx, release)
			})
			ready(t, h, entered)
			rejected := start(t, h, func(ctx context.Context, s store) error {
				_, err := s.admit(ctx, expected, h.key, "never-created")
				return err
			})
			// Completion with the namespace still held proves the rejection preceded it.
			requireError(t, finish(t, h, rejected), want)

			for _, table := range []string{"rs_slot", "rs_lookup", "rs_ledger"} {
				equal(t, h, 0, "SELECT count(*) FROM "+table)
			}

			unlock()
			if err := finish(t, h, holder); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestReleaseRechecksCurrentControlAfterActualWait(t *testing.T) {
	h := setup(t)
	admitted(t, h, "inc-a")
	mustRun(t, h, func(ctx context.Context, s store) error { return s.retire(ctx, h.key, "inc-a", 1, nil) })
	release, unlock := gate()
	defer unlock()

	entered := make(chan struct{})
	// Control-only mutation fixture, not a model of all production writer ranks.
	change := start(
		t,
		h,
		func(ctx context.Context, s store) error {
			if _, err := s.scope.Exec(ctx, s.pool, "UPDATE rs_control SET state='PENDING',revision=2 WHERE id='control'"); err != nil {
				return err
			}

			close(entered)
			return hold(ctx, release)
		},
	)
	ready(t, h, entered)
	worker := start(t, h, func(ctx context.Context, s store) error { return s.release(ctx, h.key, "inc-a", 2, nil) })
	blockedBy(t, h, worker, change)
	unlock()
	if err := finish(t, h, change); err != nil {
		t.Fatal(err)
	}

	requireError(t, finish(t, h, worker), errNotEligible)
	equal(t, h, 1, "SELECT count(*) FROM rs_slot WHERE mode='BLOCKED' AND version=2")
	equal(t, h, 1, "SELECT count(*) FROM rs_lookup")
	equal(t, h, 0, "SELECT count(*) FROM rs_work WHERE id='release:inc-a'")
}
