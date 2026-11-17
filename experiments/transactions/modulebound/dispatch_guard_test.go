package modulebound_test

import (
	"context"
	"errors"
	"testing"

	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/analysis"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord"
	rc "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/contract"
)

func TestQueueClaimSkipsLockedDispatchWithoutScopeLock(t *testing.T) {
	h := setupInputs(t)
	admitTwo(t, h)
	release := make(chan struct{})
	first := make(chan rc.Ticket, 1)
	second := make(chan rc.Ticket, 1)
	one := start(t, h, claimAction("one", first), release)
	ready(t, one)
	two := start(t, h, claimAction("two", second), nil)
	if err := finish(t, two); err != nil {
		t.Fatal(err)
	}

	a, b := <-first, <-second
	if a.Run != "job1" || b.Run != "job2" || a.Attempt != 1 || b.Attempt != 1 {
		t.Fatalf("dispatch claimed twice or did not skip lock: %#v %#v", a, b)
	}

	close(release)
	if err := finish(t, one); err != nil {
		t.Fatal(err)
	}
}

func TestClaimCommitBeforeScopeReentryAvoidsQueueLockInversion(t *testing.T) {
	h := setupInputs(t)
	admitTwo(t, h)
	releaseClaim := make(chan struct{})
	releaseDelete := make(chan struct{})
	tickets := make(chan rc.Ticket, 1)
	claimJob := start(t, h, claimAction("worker", tickets), releaseClaim)
	ready(t, claimJob)
	d := start(t, h, deleteInputs("queue-delete"), releaseDelete)
	blocked(t, h, d, claimJob) // Deletion holds scopes and waits for dispatch only.
	close(releaseClaim)
	if err := finish(t, claimJob); err != nil {
		t.Fatal(err)
	}

	ready(t, d)
	p := start(t, h, finishInput(<-tickets), nil) // A new transaction, after claim commit.
	blocked(t, h, p, d)
	close(releaseDelete)
	if err := finish(t, d); err != nil {
		t.Fatal(err)
	}

	if err := finish(t, p); !errors.Is(err, rc.ErrBlocked) {
		t.Fatalf("claimed work published after deletion: %v", err)
	}

	inputSnapshot(t, h, "queue-delete", 2, 4, 2)
	equal(t, h, 0, "SELECT count(*) FROM mb_revisions WHERE id='norm-job1'")
	equal(t, h, 0, "SELECT count(*) FROM iq_dispatch WHERE state='DONE'")
}

func TestExpiredLeaseCannotPublishEvenWithoutReclaim(t *testing.T) {
	h := setupInputs(t)
	if err := h.run(admit(input("s1"), "job1")); err != nil {
		t.Fatal(err)
	}

	ticket := claim(t, h, "worker")
	if _, err := h.pool.Exec(context.Background(), "UPDATE iq_dispatch SET lease_expires=clock_timestamp()-interval '1 second' WHERE run_id='job1'"); err != nil {
		t.Fatal(err)
	}

	if err := h.run(finishInput(ticket)); !errors.Is(err, rc.ErrLeaseLost) {
		t.Fatalf("expired lease published: %v", err)
	}

	equal(t, h, 0, "SELECT count(*) FROM mb_revisions WHERE id='norm-job1'")
	equal(t, h, 1, "SELECT count(*) FROM iq_runs WHERE state='PENDING'")
}

func TestReclaimedAttemptFencesOldWorker(t *testing.T) {
	for _, owner := range []string{"same-worker", "other-worker"} {
		t.Run(owner, func(t *testing.T) {
			h := setupInputs(t)
			if err := h.run(admit(input("s1"), "job1")); err != nil {
				t.Fatal(err)
			}

			old := claim(t, h, "same-worker")
			if _, err := h.pool.Exec(context.Background(), "UPDATE iq_dispatch SET lease_expires=clock_timestamp()-interval '1 second' WHERE run_id='job1'"); err != nil {
				t.Fatal(err)
			}

			current := claim(t, h, owner)
			if current.Attempt != old.Attempt+1 || current.Run != old.Run {
				t.Fatal("reclaim did not advance attempt")
			}

			if err := h.run(finishInput(old)); !errors.Is(err, rc.ErrLeaseLost) {
				t.Fatalf("old worker accepted: %v", err)
			}

			equal(t, h, 0, "SELECT count(*) FROM mb_revisions WHERE id='norm-job1'")
			if err := h.run(finishInput(current)); err != nil {
				t.Fatal(err)
			}

			if err := h.run(finishInput(current)); !errors.Is(err, rc.ErrLeaseLost) {
				t.Fatalf("completed dispatch republished: %v", err)
			}

			equal(t, h, 1, "SELECT count(*) FROM mb_revisions WHERE id='norm-job1'")
		})
	}
}

func TestForgedTicketCannotChooseAnotherScopeOrGeneration(t *testing.T) {
	h := setupInputs(t)
	if err := h.run(admit(input("s1"), "job1")); err != nil {
		t.Fatal(err)
	}

	ticket := claim(t, h, "worker")

	for _, forge := range []func(*rc.Ticket){
		func(t *rc.Ticket) {
			t.Input.Target = rc.Target{
				Actor:   "bob",
				Account: "z",
				Book:    "c",
			}
		},
		func(t *rc.Ticket) { t.Input.Artifacts[0].Generation++ },
	} {
		bad := ticket
		forge(&bad)
		if err := h.run(finishInput(bad)); !errors.Is(err, rc.ErrTicketMismatch) {
			t.Fatalf("forged ticket accepted: %v", err)
		}
	}

	if err := h.run(finishInput(ticket)); err != nil {
		t.Fatal(err)
	}
}

func TestChildInventoryDatabaseFailureRollsBackParentDeletion(t *testing.T) {
	h := setupInputs(t)
	admitTwo(t, h)
	if _, err := h.pool.Exec(context.Background(), "ALTER TABLE iq_targets ADD CONSTRAINT fail_inventory CHECK(kind<>'dispatch')"); err != nil {
		t.Fatal(err)
	}

	if err := h.run(deleteInputs("bad-inventory")); err == nil {
		t.Fatal("expected DB inventory error")
	}

	for _, table := range []string{
		"mb_deletions",
		"mb_record_targets",
		"mb_analysis_deletions",
		"mb_analysis_targets",
		"iq_inventory",
		"iq_targets",
	} {
		equal(t, h, 0, "SELECT count(*) FROM "+table)
	}

	equal(t, h, 0, "SELECT generation FROM mb_books WHERE id='b'")
	equal(t, h, 0, "SELECT count(*) FROM mb_books WHERE blocked")
}

func TestBookDeletionBlocksGrantAndClaimedCompletion(t *testing.T) {
	h := setupInputs(t)
	if err := h.run(admit(input("s1"), "job1")); err != nil {
		t.Fatal(err)
	}

	ticket := claim(t, h, "worker")
	if err := h.run(deleteInputs("book")); err != nil {
		t.Fatal(err)
	}

	if err := h.run(finishInput(ticket)); !errors.Is(err, rc.ErrBlocked) {
		t.Fatalf("blocked Book completed: %v", err)
	}

	if err := h.run(func(ctx context.Context, r tradingrecord.Bound, a analysis.Bound) error {
		return r.Importing.Grant(ctx, input("s1"), "late-grant")
	}); !errors.Is(err, rc.ErrBlocked) {
		t.Fatalf("blocked Book grant accepted: %v", err)
	}

	inputSnapshot(t, h, "book", 2, 4, 1)
}
