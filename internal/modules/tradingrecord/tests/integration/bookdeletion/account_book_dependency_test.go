package bookdeletion_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

func TestAccountWorkerRecordsIndependentBookProofFromTheCommittedReceipt(t *testing.T) {
	f, bookWorker, bookLease := prepareBookCompletion(t)
	f.installAccountAdmission(t)
	f.admitAccountForWorker(t)
	worker := f.accountWorker(t)
	id := bookLease.BookID
	plan, err := worker.Plan(f.context, f.claimAccount(t, worker), 0, 1)
	if err != nil || len(plan.Books) != 1 || plan.Books[0].Disposition != accountdelete.BookWaiting {
		t.Fatalf("independent Book with a live lease was not pending: %v", err)
	}
	if proof, err := worker.VerifyBookDependency(f.context, plan.Lease, id); !errors.Is(err, accountdelete.ErrBookProofUnconfirmed) || proof.BookRequestID != 0 {
		t.Fatalf("uncommitted Book was accepted: %v", err)
	}

	if completed, err := bookWorker.Complete(f.context, bookLease); err != nil || !completed {
		t.Fatalf("complete the original independent Book: %v", err)
	}
	proof, err := worker.VerifyBookDependency(f.context, plan.Lease, id)
	if err != nil || proof.BookRequestID != requestID || proof.BookID != id || proof.VerifiedAt.IsZero() {
		t.Fatalf("verified dependency was not recorded: %+v, %v", proof, err)
	}
	again, err := worker.VerifyBookDependency(f.context, plan.Lease, id)
	if err != nil || again != proof {
		t.Fatalf("repeat verification changed the receipt: %+v, %v", again, err)
	}

	resumed, err := worker.Plan(f.context, plan.Lease, 0, 1)
	if err != nil || len(resumed.Books) != 1 || !resumed.Books[0].ProofRecorded ||
		resumed.Books[0].Disposition != accountdelete.BookProofRequired {
		t.Fatalf("plan did not expose recorded evidence: %+v, %v", resumed.Books, err)
	}
	f.expectAccountState(t, `
SELECT EXISTS(
    SELECT 1 FROM trading_account_deletion_book_proofs p
    JOIN trading_deletion_requests a ON a.id=p.request_id
    JOIN trading_deletion_requests b ON b.id=p.book_request_id
    WHERE a.id=$1 AND a.target_id=$2 AND a.state='CANCELLING_JOBS' AND a.execution_lease_token IS NOT NULL
        AND a.deletion_generation=p.account_generation AND b.deletion_generation=p.book_generation
        AND b.version=p.book_version AND b.completed_at=p.book_completed_at)
AND NOT EXISTS(SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`)
}

func TestAccountWorkerLeavesIncompleteOrMismatchedBookProofPending(t *testing.T) {
	cases := []struct {
		name string
		sql  string
	}{
		{"wrong parent", "UPDATE trading_book_deletion_parents SET account_id=202"},
		{"missing checkpoint", "DELETE FROM trading_deletion_checkpoints WHERE component='RAW_KEYS'"},
		{"late checkpoint", "UPDATE trading_deletion_checkpoints SET verified_at=clock_timestamp()+interval '1 hour' WHERE component='PRIMARY_DATA'"},
		{"missing Compute proof", "UPDATE trading_deletion_runtime_tasks SET verified_at=NULL"},
		{"late locator adoption", "UPDATE trading_source_artifacts SET object_key='objects/" + rawCopyObjectID + "' WHERE id=202"},
		{"wrong Analysis generation", "UPDATE trading_analysis_book_deletion_worksets SET deletion_generation=deletion_generation+1"},
		{"reprocessing task remains", "INSERT INTO trading_reprocessing_book_deletion_tasks SELECT request_id,123 FROM trading_reprocessing_book_deletion_worksets"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, worker, lease, id := prepareAccountDependency(t)
			f.exec(t, tc.sql)

			proof, err := worker.VerifyBookDependency(f.context, lease, id)
			if !errors.Is(err, accountdelete.ErrBookProofUnconfirmed) || proof.BookRequestID != 0 {
				t.Fatalf("invalid Book proof was accepted: %+v, %v", proof, err)
			}
			f.assertNoAccountBookProof(t)
		})
	}
}

func TestAccountWorkerRejectsStaleLeaseAndRechecksRecordedBookProof(t *testing.T) {
	f, worker, lease, id := prepareAccountDependency(t)
	stale := lease
	stale.Version--
	if _, err := worker.VerifyBookDependency(f.context, stale, id); !errors.Is(err, accountdelete.ErrLeaseLost) {
		t.Fatalf("stale Account lease verified Book work: %v", err)
	}
	f.assertNoAccountBookProof(t)
	if _, err := worker.VerifyBookDependency(f.context, lease, id); err != nil {
		t.Fatal(err)
	}

	f.exec(t, "DELETE FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='RAW_KEYS'", requestID)
	if _, err := worker.VerifyBookDependency(f.context, lease, id); !errors.Is(err, accountdelete.ErrBookProofUnconfirmed) {
		t.Fatalf("recorded verification hid a missing Book checkpoint: %v", err)
	}
	f.exec(t, "UPDATE trading_deletion_requests SET version=version+1 WHERE id=$1", requestID)
	latest, err := worker.Plan(f.context, lease, 0, 1)
	if err != nil || len(latest.Books) != 1 || latest.Books[0].ProofRecorded {
		t.Fatalf("proof remained linked to a different Book receipt version: %v", err)
	}
}

func TestAccountWorkerRecoversBookVerificationAfterCommitReplyIsLost(t *testing.T) {
	f, worker, lease, id := prepareAccountDependency(t)

	var wire *postgres.CommitWire
	var fault *postgres.CommitFaultConn
	config := f.db.Pool.Config()
	config.ConnConfig.Tracer = queryStart(func(data pgx.TraceQueryStartData) {
		if data.SQL == "commit" && fault == nil {
			fault = wire.Arm(postgres.CommitResponseHidden, nil)
		}
	})
	wire = postgres.OpenCommitWire(t, f.context, config)
	interrupted := f.db
	interrupted.Pool = wire.Pool

	proof, err := bindFixture(t, f.context, interrupted).accountWorker(t).VerifyBookDependency(f.context, lease, id)
	if !errors.Is(err, accountdelete.ErrLeaseOutcomeUnknown) || proof.BookRequestID != 0 ||
		fault == nil || !fault.Triggered() || fault.Tag() != "COMMIT" {
		t.Fatalf("ambiguous commit exposed an unconfirmed proof: %+v, %v", proof, err)
	}
	recovered, err := worker.VerifyBookDependency(f.context, lease, id)
	if err != nil || recovered.BookRequestID != requestID {
		t.Fatalf("original Book dependency verification was not recoverable: %+v, %v", recovered, err)
	}
}

func prepareAccountDependency(t *testing.T) (fixture, *deletion.AccountWorker, accountdelete.Lease, int64) {
	t.Helper()

	f, bookWorker, bookLease := prepareBookCompletion(t)
	if completed, err := bookWorker.Complete(f.context, bookLease); err != nil || !completed {
		t.Fatalf("complete independent Book: %v", err)
	}
	f.installAccountAdmission(t)
	f.admitAccountForWorker(t)
	worker := f.accountWorker(t)
	plan, err := worker.Plan(f.context, f.claimAccount(t, worker), 0, 1)
	if err != nil || len(plan.Books) != 1 || plan.Books[0].Disposition != accountdelete.BookProofRequired {
		t.Fatalf("plan completed Book dependency: %v", err)
	}
	return f, worker, plan.Lease, bookLease.BookID
}

func (f fixture) assertNoAccountBookProof(t *testing.T) {
	t.Helper()
	f.expectAccountState(t, `
SELECT EXISTS(SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2 AND state='CANCELLING_JOBS')
AND NOT EXISTS(SELECT 1 FROM trading_account_deletion_book_proofs WHERE request_id=$1)
AND NOT EXISTS(SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`)
}
