package importcreate_test

import (
	"context"
	"crypto/x509"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// The receiver takes a lease of at least 45 request timeouts, so both are as short as a loopback Compute allows.
const (
	shortResultLease   = 9 * time.Second
	shortResultRequest = 200 * time.Millisecond
)

// shortLease is a receiver run the way the Worker runs it: one run has the lease as its deadline.
func (r resultRig) shortLease(t *testing.T) func(context.Context) (bool, error) {
	t.Helper()
	roots := x509.NewCertPool()
	roots.AddCert(r.server.Certificate())
	module, err := tradingrecord.New(r.pool)
	if err != nil {
		t.Fatal(err)
	}
	// A statement canceled inside a transaction closes its connection, so the rollback that follows reports a failure.
	runner, err := database.NewRunner(r.pool, database.Options{
		CleanupTimeout: 3 * time.Second,
		ObserveCleanup: func(error) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	receiver, err := module.NewNormalizationReceiver(runner, tradingrecord.NormalizationResultOptions{
		ComputeOrigin: r.server.URL, ComputeRootCAs: roots,
		Credential:     func(context.Context) (string, error) { return "test-internal-key", nil },
		RequestTimeout: shortResultRequest, Lease: shortResultLease, WorkspaceRoot: r.workspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(receiver.Close)

	return func(parent context.Context) (bool, error) {
		ctx, cancel := context.WithTimeout(parent, shortResultLease)
		defer cancel()
		return receiver.Tick(ctx)
	}
}

// stall makes one write of a result take far longer than the short lease. The statement is canceled with the tick.
func (r resultRig) stall(t *testing.T, table, condition string) {
	t.Helper()
	if _, err := r.pool.Exec(r.ctx, `
CREATE FUNCTION stall_result() RETURNS trigger LANGUAGE plpgsql AS
$$ BEGIN PERFORM pg_sleep(60); RETURN NEW; END $$;
CREATE TRIGGER stall_result BEFORE INSERT ON `+table+` FOR EACH ROW WHEN (`+condition+`)
EXECUTE FUNCTION stall_result()`); err != nil {
		t.Fatal(err)
	}
}

// expire ends a lease that a run left behind, without changing when the dispatch is due.
func (r resultRig) expire(t *testing.T) {
	t.Helper()
	if _, err := r.pool.Exec(r.ctx, `UPDATE trading_normalization_dispatches
SET lease_expires_at=now()-interval '1 second' WHERE lease_owner IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
}

func (r resultRig) allowAttempts(t *testing.T, attempts int) {
	t.Helper()
	r.exec(t, `UPDATE trading_normalization_runs
SET retry_policy_json=jsonb_set(retry_policy_json,'{maxAttempts}',to_jsonb($1::int))`, attempts)
}

func TestResultThatOutlivesTheLeaseIsRecordedAndSpendsTheBudget(t *testing.T) {
	r := newResultRig(t)
	r.allowAttempts(t, 2)
	r.stall(t, "trading_normalization_staged_items", "true")
	receive := r.shortLease(t)

	handled, err := receive(r.ctx)
	if !handled || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("the run did not report its deadline", handled, err)
	}
	got := r.received(t)
	if got.dispatch != "RESULT_READY" || got.session != "VALIDATING" || got.leased ||
		got.last != "TEMPORARY_DEPENDENCY_FAILURE" {
		t.Fatalf("the timeout was not recorded: %+v", got)
	}

	r.due(t)
	if handled, err := receive(r.ctx); !handled || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("the run did not report its deadline", handled, err)
	}
	r.mustFail(t, "TEMPORARY_DEPENDENCY_FAILURE")
}

// A result that cannot finish is due later than the results behind it.
func TestResultThatOutlivesTheLeaseLetsTheNextResultThrough(t *testing.T) {
	r := newResultRig(t)
	// The first result waits with a complete stage, so only its publication is left.
	r.pause(t, true)
	r.mustReceive(t, true)
	r.pause(t, false)
	second := r.addSession(t, r.book, 2, documentOf(t, "testdata/overlapping-import-v1.json", "overlapping"))
	r.exec(t, `UPDATE trading_normalization_dispatches d SET next_attempt_at=now()-interval '1 hour'
FROM trading_normalization_runs n WHERE n.id=d.run_id AND n.import_session_id=$1`, r.session)
	r.stall(t, "trading_ledger_revisions", "NEW.import_session_id="+strconv.FormatInt(r.session, 10))
	receive := r.shortLease(t)

	if handled, err := receive(r.ctx); !handled || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("the run did not report its deadline", handled, err)
	}
	r.expire(t)
	if handled, err := receive(r.ctx); !handled || err != nil {
		t.Fatal("the next result was not handled", handled, err, r.outcome(t, r.session))
	}

	if got := r.outcome(t, second); got != (sessionOutcome{"ACCEPTED", "", "PUBLISHED"}) {
		t.Fatalf("second: %+v", got)
	}
	if got := r.outcome(t, r.session); got != (sessionOutcome{"VALIDATING", "TEMPORARY_DEPENDENCY_FAILURE", "RESULT_READY"}) {
		t.Fatalf("first: %+v", got)
	}
}

// A draining Worker cancels a run that still had time, which is no failure of the result.
func TestResultRunThatTheWorkerCancelsRecordsNothing(t *testing.T) {
	r := newResultRig(t)
	r.stall(t, "trading_normalization_staged_items", "true")
	receive := r.shortLease(t)

	draining, cancel := context.WithCancel(r.ctx)
	defer cancel()
	time.AfterFunc(2*time.Second, cancel)

	if handled, err := receive(draining); !handled || !errors.Is(err, context.Canceled) {
		t.Fatal("the run did not report its cancellation", handled, err)
	}
	if got := r.received(t); got.dispatch != "RESULT_READY" || !got.leased || got.last != "" {
		t.Fatalf("%+v", got)
	}
}
