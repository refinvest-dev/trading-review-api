package importpinorigin_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

func TestCommitTransportLoss_OriginalReceiptResolutionWithoutReadmission(t *testing.T) {
	for _, test := range []struct {
		name string
		mode int32
	}{
		{name: "commit-not-sent", mode: postgres.CommitNotSent},
		{name: "server-committed-response-hidden", mode: postgres.CommitResponseHidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := setup(t)
			f := wireCommit(t, h)
			req := baseRequest()
			p := fixturePrepared(t, 1301)

			attempt := f.admit(h.ctx, req, p, test.mode, nil)
			f.requireUnknown(t, attempt)
			f.replaced(t, attempt.pid)

			result, err := h.resolve(h.ctx, req)
			if test.mode == postgres.CommitNotSent {
				if attempt.conn.Sent() || !errors.Is(err, errNoCommittedReceipt) || result != (receipt{}) {
					t.Fatalf("unsent commit produced a receipt or another admission: %v", err)
				}
				expectNativeRows(t, h, 0)
				return
			}
			if !attempt.conn.Sent() || attempt.conn.Tag() != "COMMIT" || err != nil {
				t.Fatalf("server commit/original recovery not observed: %v", err)
			}
			requireOriginal(t, result, p)
			expectNativeRows(t, h, 1)

			// Repeated recovery also uses no current provider, preparation or new ID.
			replay, err := h.resolve(h.ctx, req)
			if err != nil || replay != result {
				t.Fatalf("repeated resolution changed the original receipt: %v", err)
			}
			expectNativeRows(t, h, 1)
		})
	}
}

func TestCommitResponseLoss_CancelledRequest_UsesIndependentRecoveryContext(t *testing.T) {
	h := setup(t)
	f := wireCommit(t, h)
	req := baseRequest()
	p := fixturePrepared(t, 1302)
	requestCtx, cancel := context.WithCancel(h.ctx)
	defer cancel()

	attempt := f.admit(requestCtx, req, p, postgres.CommitResponseHidden, cancel)
	f.requireUnknown(t, attempt)
	if requestCtx.Err() != context.Canceled || attempt.conn.Tag() != "COMMIT" {
		t.Fatal("request cancellation was not after the actual server commit")
	}
	result, err := h.resolve(requestCtx, req)
	if !errors.Is(err, context.Canceled) || result != (receipt{}) {
		t.Fatalf("cancelled request context was reused for recovery: %v", err)
	}

	result, err = h.resolve(h.ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	requireOriginal(t, result, p)
	expectNativeRows(t, h, 1)
	f.replaced(t, attempt.pid)
}

// The deferred trigger is only a deterministic commit barrier in this disposable
// schema. It is not a proposed business trigger, lock key or production protocol.
const commitBarrierDDL = `
CREATE FUNCTION ip_delay_commit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(hashtext(TG_TABLE_SCHEMA), NEW.session_id::integer);
    RETURN NEW;
END $$;
CREATE CONSTRAINT TRIGGER ip_delay_commit
AFTER INSERT ON ip_origins DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW EXECUTE FUNCTION ip_delay_commit();
`

func TestUnknownWhileBackendCanCommit_ReadMissAndExpiredProbeDoNotAuthorizeCreation(t *testing.T) {
	h := setup(t)
	f := wireCommit(t, h)
	req := baseRequest()
	p := fixturePrepared(t, 1401)
	if _, err := h.pool.Exec(h.ctx, commitBarrierDDL); err != nil {
		t.Fatal(err)
	}
	release, unlock := gate(t)
	locked := make(chan struct{})
	blocker := start(t, h, func(ctx context.Context, s store) error {
		if _, err := s.scope.Exec(ctx, s.pool,
			"SELECT pg_advisory_xact_lock(hashtext(current_schema()), $1::integer)", p.id,
		); err != nil {
			return err
		}
		close(locked)
		return hold(ctx, release)
	})
	ready(t, h, locked)

	// A real COMMIT reaches the backend; the proxy's client side fails while
	// its server side can still commit. Cleanup/cancel traffic is also lost.
	attempt := f.admit(h.ctx, req, p, postgres.CommitResponseDetached, nil)
	f.requireUnknown(t, attempt)
	if !attempt.conn.Sent() {
		t.Fatal("COMMIT did not reach the actual socket")
	}
	blockedBy(t, h, job{pid: attempt.pid}, blocker)
	expectNativeRows(t, h, 0)

	// A bounded recovery must wait on the original unique namespace despite
	// SELECT seeing zero rows. Let its real deadline expire while it is blocked.
	probeCtx, cancelProbe := context.WithTimeout(h.ctx, 5*time.Second)
	defer cancelProbe()
	probeHarness := *h
	probeHarness.ctx = probeCtx
	var cleanupObserved error
	probeRunner, err := database.NewRunner(h.pool, database.Options{
		CleanupTimeout: 3 * time.Second,
		ObserveCleanup: func(err error) { cleanupObserved = err },
	})
	if err != nil {
		t.Fatal(err)
	}
	probeHarness.runner = probeRunner
	var probeResult receipt
	probe := start(t, &probeHarness, func(ctx context.Context, s store) error {
		var err error
		probeResult, err = resolveOriginal(ctx, s, req)
		return err
	})
	blockedBy(t, h, probe, job{pid: attempt.pid})
	probeErr := finish(t, h, probe)
	if !errors.Is(probeErr, context.DeadlineExceeded) || probeResult != (receipt{}) ||
		errors.Is(probeErr, errNoCommittedReceipt) {
		t.Fatalf("unresolved fence timeout became absence/new receipt: %v", probeErr)
	}
	if errors.Is(probeErr, database.ErrRollbackCleanup) != (cleanupObserved != nil) ||
		(cleanupObserved != nil && !errors.Is(cleanupObserved, database.ErrRollbackCleanup)) {
		t.Fatal("probe cleanup failure was hidden or lost its original deadline cause")
	}
	expectNativeRows(t, h, 0)
	blockedBy(t, h, job{pid: attempt.pid}, blocker)

	var recovered receipt
	resolver := start(t, h, func(ctx context.Context, s store) error {
		var err error
		recovered, err = resolveOriginal(ctx, s, req)
		return err
	})
	blockedBy(t, h, resolver, job{pid: attempt.pid})
	unlock()
	if err := finish(t, h, blocker); err != nil {
		t.Fatal(err)
	}
	if err := finish(t, h, resolver); err != nil {
		t.Fatal(err)
	}
	requireOriginal(t, recovered, p)
	expectNativeRows(t, h, 1)

	// Closing this test-owned DB-side socket and observing PID disposal is
	// cleanup/evidence, not the production recovery algorithm or a terminate API.
	_ = attempt.conn.Conn.Close()
	f.replaced(t, attempt.pid)
}

func TestUnknownRecovery_CurrentGuardFingerprintAndOwnerRemainRequired(t *testing.T) {
	for _, mode := range []string{"fingerprint", "other-owner", "blocked-book"} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			f := wireCommit(t, h)
			req := baseRequest()
			p := fixturePrepared(t, 1501)
			attempt := f.admit(h.ctx, req, p, postgres.CommitResponseHidden, nil)
			f.requireUnknown(t, attempt)
			f.replaced(t, attempt.pid)

			probe := req
			want := errConflict
			switch mode {
			case "fingerprint":
				probe.fingerprint = "different-input"
			case "other-owner":
				probe.owner, probe.book = 8, 20
				want = errNoCommittedReceipt
			case "blocked-book":
				if err := h.run(func(ctx context.Context, s store) error {
					if err := s.guard(ctx, req); err != nil {
						return err
					}
					_, err := s.scope.Exec(ctx, s.pool, "UPDATE ip_books SET blocked=true WHERE id=$1", req.book)
					return err
				}); err != nil {
					t.Fatal(err)
				}
				want = errBlocked
			}

			result, err := h.resolve(h.ctx, probe)
			if !errors.Is(err, want) || result != (receipt{}) || errors.Is(err, database.ErrCommitUnknown) {
				t.Fatalf("recovery bypassed semantic/current ownership checks: %v", err)
			}
			expectNativeRows(t, h, 1)
			expectCount(t, h, 1, "SELECT count(*) FROM ip_requests WHERE owner_id=7 AND resource_id=$1", p.id)
		})
	}
}
