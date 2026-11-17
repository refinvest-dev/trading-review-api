package modulebound_test

import (
	"context"
	"errors"
	"testing"

	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/analysis"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord"
	rc "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/contract"
)

func TestInputAdmissionIsSessionOwnedAndAtomic(t *testing.T) {
	h := setupInputs(t)
	if _, err := h.pool.Exec(context.Background(), "ALTER TABLE iq_dispatch ADD CONSTRAINT fail_admit CHECK(run_id<>'bad')"); err != nil {
		t.Fatal(err)
	}

	if err := h.run(admit(input("s1"), "bad")); err == nil {
		t.Fatal("expected dispatch DB error")
	}

	equal(t, h, 0, "SELECT count(*) FROM iq_runs")
	equal(t, h, 0, "SELECT count(*) FROM iq_sessions WHERE active_run IS NOT NULL")
	if err := h.run(admit(input("s1"), "job1")); err != nil {
		t.Fatal(err)
	}

	if err := h.run(admit(input("s1"), "second")); !errors.Is(err, rc.ErrActiveRun) {
		t.Fatalf("parallel session run accepted: %v", err)
	}

	equal(t, h, 1, "SELECT count(*) FROM iq_runs")
	equal(t, h, 1, "SELECT count(*) FROM iq_dispatch")
}

func TestSessionAndArtifactParentRelationshipsAreRechecked(t *testing.T) {
	h := setupInputs(t)
	foreignSession := input("other")
	foreignArtifact := input("s1")
	foreignArtifact.Artifacts[1].ID = "s2-a"

	for _, in := range []rc.Input{foreignSession, foreignArtifact} {
		if err := h.run(admit(in, "bad")); !errors.Is(err, rc.ErrDenied) {
			t.Fatalf("wrong parent accepted: %v", err)
		}
	}

	equal(t, h, 0, "SELECT count(*) FROM iq_runs")
}

func TestArtifactLocksUseStableIDOrderWithoutChangingPinnedOrder(t *testing.T) {
	h := setupInputs(t)
	in := input("s1")
	in.Artifacts[0], in.Artifacts[1] = in.Artifacts[1], in.Artifacts[0]
	ctx := context.Background()
	conn, err := h.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()

	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)

	if _, err = tx.Exec(ctx, "SELECT id FROM iq_artifacts WHERE id='s1-a' FOR UPDATE"); err != nil {
		t.Fatal(err)
	}

	p := start(t, h, admit(in, "reversed"), nil)
	blocked(t, h, p, process{pid: int32(conn.Conn().PgConn().PID())})
	// While waiting for 'a', the worker must not already hold 'b'.
	if _, err = h.pool.Exec(ctx, "SELECT id FROM iq_artifacts WHERE id='s1-b' FOR UPDATE NOWAIT"); err != nil {
		t.Fatalf("artifact lock order followed caller order: %v", err)
	}

	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	if err = finish(t, p); err != nil {
		t.Fatal(err)
	}

	ticket := claim(t, h, "worker")
	if ticket.Input != in {
		t.Fatal("lock sorting rewrote immutable input order")
	}

	if err = h.run(finishInput(ticket)); err != nil {
		t.Fatal(err)
	}
}

func TestRawDeletionPreservesPinnedInputAndOtherSession(t *testing.T) {
	h := setupInputs(t)
	admitTwo(t, h)
	one, two := claim(t, h, "one"), claim(t, h, "two")
	remove := func(ctx context.Context, r tradingrecord.Bound, a analysis.Bound) error {
		return r.Importing.DeleteArtifact(ctx, input("s1"), "s1-a")
	}
	if err := h.run(remove); err != nil {
		t.Fatal(err)
	}

	if err := h.run(remove); err != nil {
		t.Fatal(err)
	}

	equal(t, h, 1, "SELECT generation FROM iq_artifacts WHERE id='s1-a' AND deleted")
	equal(t, h, 0, "SELECT generation FROM mb_books WHERE id='b'")
	equal(t, h, 0, "SELECT (input->'Artifacts'->0->>'Generation')::bigint FROM iq_runs WHERE id='job1'")
	if err := h.run(finishInput(one)); !errors.Is(err, rc.ErrInputUnavailable) {
		t.Fatalf("deleted source accepted: %v", err)
	}

	if err := h.run(func(ctx context.Context, r tradingrecord.Bound, a analysis.Bound) error {
		return r.Importing.Grant(ctx, input("s1"), "late")
	}); !errors.Is(err, rc.ErrInputUnavailable) {
		t.Fatalf("grant after raw delete accepted: %v", err)
	}

	if err := h.run(finishInput(two)); err != nil {
		t.Fatalf("independent session invalidated: %v", err)
	}

	equal(t, h, 1, "SELECT count(*) FROM mb_revisions WHERE id='r1'")
	equal(t, h, 1, "SELECT count(*) FROM mb_analyses WHERE id='a1'")
	equal(t, h, 0, "SELECT count(*) FROM mb_revisions WHERE id='norm-job1'")
	equal(t, h, 1, "SELECT count(*) FROM mb_revisions WHERE id='norm-job2'")
}

func TestExpiredArtifactPreventsAdmissionAndGrant(t *testing.T) {
	h := setupInputs(t)
	if _, err := h.pool.Exec(context.Background(), "UPDATE iq_artifacts SET available_until=clock_timestamp()-interval '1 second' WHERE id='s1-a'"); err != nil {
		t.Fatal(err)
	}

	if err := h.run(admit(input("s1"), "expired")); !errors.Is(err, rc.ErrInputUnavailable) {
		t.Fatalf("expired admission accepted: %v", err)
	}

	if err := h.run(func(ctx context.Context, r tradingrecord.Bound, a analysis.Bound) error {
		return r.Importing.Grant(ctx, input("s1"), "expired")
	}); !errors.Is(err, rc.ErrInputUnavailable) {
		t.Fatalf("expired grant accepted: %v", err)
	}

	equal(t, h, 0, "SELECT count(*) FROM iq_grants")
	equal(t, h, 0, "SELECT count(*) FROM iq_runs")
}

func TestSessionInvalidationBlocksClaimedResultWithoutChangingInput(t *testing.T) {
	h := setupInputs(t)
	if err := h.run(admit(input("s1"), "job1")); err != nil {
		t.Fatal(err)
	}

	ticket := claim(t, h, "worker")
	if err := h.run(func(ctx context.Context, r tradingrecord.Bound, a analysis.Bound) error {
		return r.Importing.InvalidateSession(ctx, input("s1"))
	}); err != nil {
		t.Fatal(err)
	}

	if err := h.run(finishInput(ticket)); !errors.Is(err, rc.ErrBlocked) {
		t.Fatalf("invalidated session published: %v", err)
	}

	equal(t, h, 0, "SELECT (input->>'SessionGeneration')::bigint FROM iq_runs WHERE id='job1'")
	equal(t, h, 0, "SELECT count(*) FROM mb_revisions WHERE id='norm-job1'")
}

func TestDeletionPreventsNewSessionAndPinsChildInventory(t *testing.T) {
	h := setupInputs(t)
	admitTwo(t, h)
	release := make(chan struct{})
	d := start(t, h, deleteInputs("children"), release)
	ready(t, d)
	create := func(ctx context.Context, r tradingrecord.Bound, a analysis.Bound) error {
		return r.Importing.CreateSession(ctx, input("s3"))
	}
	p := start(t, h, create, nil)
	blocked(t, h, p, d)
	close(release)
	if err := finish(t, d); err != nil {
		t.Fatal(err)
	}

	if err := finish(t, p); !errors.Is(err, rc.ErrBlocked) {
		t.Fatalf("new child after deletion accepted: %v", err)
	}

	inputSnapshot(t, h, "children", 2, 4, 2)
	equal(t, h, 0, "SELECT count(*) FROM iq_sessions WHERE id='s3'")
}

func TestCommittedSessionCreationIsIncludedInDeletionInventory(t *testing.T) {
	h := setupInputs(t)
	admitTwo(t, h)
	release := make(chan struct{})
	create := func(ctx context.Context, r tradingrecord.Bound, a analysis.Bound) error {
		return r.Importing.CreateSession(ctx, input("s3"))
	}
	p := start(t, h, create, release)
	ready(t, p)
	d := start(t, h, deleteInputs("new-child"), nil)
	blocked(t, h, d, p)
	close(release)
	if err := finish(t, p); err != nil {
		t.Fatal(err)
	}

	if err := finish(t, d); err != nil {
		t.Fatal(err)
	}

	inputSnapshot(t, h, "new-child", 3, 6, 2)
}

func TestCurrentGenerationCannotReplaceImmutableRunPin(t *testing.T) {
	cases := []struct {
		name, sql string
		change    func(*rc.Ticket)
		want      error
	}{
		{
			"book",
			"UPDATE mb_books SET generation=generation+1 WHERE id='b'",
			func(t *rc.Ticket) { t.Input.BookGeneration++ },
			rc.ErrStale,
		},
		{
			"session",
			"UPDATE iq_sessions SET generation=generation+1 WHERE id='s1'",
			func(t *rc.Ticket) { t.Input.SessionGeneration++ },
			rc.ErrStale,
		},
		{
			"artifact",
			"UPDATE iq_artifacts SET generation=generation+1 WHERE id='s1-a'",
			func(t *rc.Ticket) { t.Input.Artifacts[0].Generation++ },
			rc.ErrInputUnavailable,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := setupInputs(t)
			if err := h.run(admit(input("s1"), "job1")); err != nil {
				t.Fatal(err)
			}

			ticket := claim(t, h, "worker")
			// Controlled generation fault, without blocked/deleted/TTL changes.
			if _, err := h.pool.Exec(context.Background(), tc.sql); err != nil {
				t.Fatal(err)
			}

			if err := h.run(finishInput(ticket)); !errors.Is(err, tc.want) {
				t.Fatalf("current generation not checked: %v", err)
			}

			changed := ticket
			tc.change(&changed)
			if err := h.run(finishInput(changed)); !errors.Is(err, rc.ErrTicketMismatch) {
				t.Fatalf("current generation substituted for immutable pin: %v", err)
			}

			equal(t, h, 0, "SELECT count(*) FROM mb_revisions WHERE id='norm-job1'")
		})
	}
}
