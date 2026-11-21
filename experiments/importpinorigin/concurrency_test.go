package importpinorigin_test

import (
	"context"
	"errors"
	"testing"
)

func TestConcurrentAdmission_NamespaceFenceKeepsOriginalWinner(t *testing.T) {
	for _, mode := range []string{"provider-unavailable", "different-preparation", "fingerprint-conflict"} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			firstPrepared := fixturePrepared(t, 601)
			secondPrepared := fixturePrepared(t, 602)
			secondPrepared.profile = "invalid-current-profile"
			req := baseRequest()
			release, unlock := gate(t)
			entered := make(chan struct{})
			var original, replay receipt
			first := start(t, h, func(ctx context.Context, s store) error {
				var err error
				original, err = s.admit(ctx, req, &firstPrepared, func(stage string) error {
					if stage == "before-commit" {
						close(entered)
						return hold(ctx, release)
					}
					return nil
				})
				return err
			})
			ready(t, h, entered)
			// Zero visible rows while the first Tx can still commit is not rollback proof.
			expectCount(t, h, 0, "SELECT count(*) FROM ip_sessions")
			expectCount(t, h, 0, "SELECT count(*) FROM ip_requests")
			var candidate *prepared
			if mode == "different-preparation" {
				candidate = &secondPrepared
			}
			secondRequest := req
			if mode == "fingerprint-conflict" {
				secondRequest.fingerprint = "different-input"
			}
			second := start(t, h, func(ctx context.Context, s store) error {
				var err error
				replay, err = s.admit(ctx, secondRequest, candidate, nil)
				return err
			})
			blockedBy(t, h, second, first)
			select {
			case <-first.result:
				t.Fatal("callback completion escaped the uncommitted transaction")
			default:
			}
			unlock()
			if err := finish(t, h, first); err != nil {
				t.Fatal(err)
			}
			err := finish(t, h, second)
			if mode == "fingerprint-conflict" {
				if !errors.Is(err, errConflict) || replay != (receipt{}) {
					t.Fatalf("different input replayed: %v", err)
				}
			} else if err != nil || replay != original || replay.id != firstPrepared.id {
				t.Fatalf("winner changed with provider/preparation: %v", err)
			}
			expectCount(t, h, 1, "SELECT count(*) FROM ip_sessions")
			expectCount(t, h, 1, "SELECT count(*) FROM ip_origins")
			expectCount(t, h, 1, "SELECT count(*) FROM ip_requests")
			expectCount(t, h, 3, "SELECT count(*) FROM ip_artifacts")
		})
	}
}

func TestSharedArtifact_AdoptionBeforeGC_RechecksAfterActualBlocking(t *testing.T) {
	h := setup(t)
	p := fixturePrepared(t, 701)
	if err := h.run(func(ctx context.Context, s store) error {
		for _, a := range []artifact{p.manifest, p.evidence, p.terms} {
			if err := s.adopt(ctx, a); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	release, unlock := gate(t)
	entered := make(chan struct{})
	adopter := start(t, h, func(ctx context.Context, s store) error {
		_, err := s.admit(ctx, baseRequest(), &p, func(stage string) error {
			if stage == "before-commit" {
				close(entered)
				return hold(ctx, release)
			}
			return nil
		})
		return err
	})
	ready(t, h, entered)
	expectCount(t, h, 0, "SELECT count(*) FROM ip_origins")
	var removed bool
	collector := start(t, h, func(ctx context.Context, s store) error {
		var err error
		removed, err = s.gc(ctx, p.terms.sha)
		return err
	})
	blockedBy(t, h, collector, adopter)
	unlock()
	if err := finish(t, h, adopter); err != nil {
		t.Fatal(err)
	}
	if err := finish(t, h, collector); err != nil || removed {
		t.Fatalf("GC removed a newly referenced artifact: %v", err)
	}
	expectCount(t, h, 3, "SELECT count(*) FROM ip_artifacts")
}

func TestSharedArtifact_GCBeforeAdoption_RecreatesExactBytes(t *testing.T) {
	h := setup(t)
	p := fixturePrepared(t, 702)
	if err := h.run(func(ctx context.Context, s store) error { return s.adopt(ctx, p.terms) }); err != nil {
		t.Fatal(err)
	}
	release, unlock := gate(t)
	entered := make(chan struct{})
	collector := start(t, h, func(ctx context.Context, s store) error {
		removed, err := s.gc(ctx, p.terms.sha)
		if err != nil || !removed {
			return errors.New("fixture GC did not remove the unreferenced row")
		}
		close(entered)
		return hold(ctx, release)
	})
	ready(t, h, entered)
	adopter := start(t, h, func(ctx context.Context, s store) error {
		_, err := s.admit(ctx, baseRequest(), &p, nil)
		return err
	})
	blockedBy(t, h, adopter, collector)
	unlock()
	if err := finish(t, h, collector); err != nil {
		t.Fatal(err)
	}
	if err := finish(t, h, adopter); err != nil {
		t.Fatal(err)
	}
	expectCount(t, h, 1, "SELECT count(*) FROM ip_artifacts WHERE content_sha256=$1 AND content_bytes=$2", p.terms.sha, p.terms.raw)
	expectCount(t, h, 1, "SELECT count(*) FROM ip_origins")
}

func TestConcurrentOwners_SamePublicMetadata_KeepSeparateBindings(t *testing.T) {
	h := setup(t)
	firstPrepared := fixturePrepared(t, 801)
	secondPrepared := fixturePrepared(t, 802)
	firstRequest := baseRequest()
	secondRequest := firstRequest
	secondRequest.owner, secondRequest.book = 8, 20
	release, unlock := gate(t)
	entered := make(chan struct{})
	first := start(t, h, func(ctx context.Context, s store) error {
		_, err := s.admit(ctx, firstRequest, &firstPrepared, func(stage string) error {
			if stage == "before-commit" {
				close(entered)
				return hold(ctx, release)
			}
			return nil
		})
		return err
	})
	ready(t, h, entered)
	second := start(t, h, func(ctx context.Context, s store) error {
		_, err := s.admit(ctx, secondRequest, &secondPrepared, nil)
		return err
	})
	blockedBy(t, h, second, first)
	unlock()
	if err := finish(t, h, first); err != nil {
		t.Fatal(err)
	}
	if err := finish(t, h, second); err != nil {
		t.Fatal(err)
	}
	expectCount(t, h, 2, "SELECT count(*) FROM ip_origins")
	expectCount(t, h, 2, "SELECT count(*) FROM ip_requests")
	expectCount(t, h, 3, "SELECT count(*) FROM ip_artifacts")
}

func TestArtifactDisappearsBetweenConflictAndLock_RollsBackThenRetriesExplicitly(t *testing.T) {
	h := setup(t)
	p := fixturePrepared(t, 803)
	if err := h.run(func(ctx context.Context, s store) error { return s.adopt(ctx, p.terms) }); err != nil {
		t.Fatal(err)
	}
	release, unlock := gate(t)
	entered := make(chan struct{})
	adopter := start(t, h, func(ctx context.Context, s store) error {
		s.afterArtifactInsert = func(ctx context.Context, digest string) error {
			close(entered)
			return hold(ctx, release)
		}
		return s.adopt(ctx, p.terms)
	})
	ready(t, h, entered)
	// ON CONFLICT DO NOTHING is not a retained row lock. Prove that GC can win
	// this exact gap, rather than relying on timing or a zero-row observation.
	if err := h.run(func(ctx context.Context, s store) error {
		var digest string
		if err := s.scope.Scan(ctx, s.pool, "SELECT content_sha256 FROM ip_artifacts WHERE content_sha256=$1 FOR UPDATE NOWAIT",
			[]any{p.terms.sha}, &digest); err != nil {
			return err
		}
		removed, err := s.gc(ctx, digest)
		if err != nil || !removed {
			return errors.New("fixture GC failed to win conflict-to-lock gap")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	unlock()
	if err := finish(t, h, adopter); !errors.Is(err, errRetry) {
		t.Fatalf("disappeared row was treated as success/corruption: %v", err)
	}
	expectCount(t, h, 0, "SELECT count(*) FROM ip_artifacts")
	// Only a known-aborted DB unit is explicitly retried with the same immutable bytes.
	if err := h.run(func(ctx context.Context, s store) error { return s.adopt(ctx, p.terms) }); err != nil {
		t.Fatal(err)
	}
	expectCount(t, h, 1, "SELECT count(*) FROM ip_artifacts WHERE content_sha256=$1 AND content_bytes=$2", p.terms.sha, p.terms.raw)
}
