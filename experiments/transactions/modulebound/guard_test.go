package modulebound_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/txscope"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/analysis"
	ac "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/analysis/contract"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord"
	rc "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/contract"
)

func TestDeletionWinsPublicationWaitsAndRechecks(t *testing.T) {
	h := setup(t)
	release := make(chan struct{})
	d := start(t, h, deletion("delete-first"), release)
	ready(t, d)
	p := start(t, h, publish(target, 0, "late"), nil)
	blocked(t, h, p, d)
	close(release)
	if err := finish(t, d); err != nil {
		t.Fatal(err)
	}

	if err := finish(t, p); !errors.Is(err, rc.ErrBlocked) {
		t.Fatalf("late publication accepted: %v", err)
	}

	snapshot(t, h, "delete-first", 1)
	equal(t, h, 0, "SELECT count(*) FROM mb_revisions WHERE id='late-r'")
	equal(t, h, 0, "SELECT count(*) FROM mb_analyses WHERE id='late-a'")
	equal(t, h, 1, "SELECT generation FROM mb_books WHERE id='b'")
}

func TestPublicationWinsDeletionIncludesCommittedResults(t *testing.T) {
	h := setup(t)
	release := make(chan struct{})
	p := start(t, h, publish(target, 0, "new"), release)
	ready(t, p)
	d := start(t, h, deletion("publication-first"), nil)
	blocked(t, h, d, p)
	close(release)
	if err := finish(t, p); err != nil {
		t.Fatal(err)
	}

	if err := finish(t, d); err != nil {
		t.Fatal(err)
	}

	snapshot(t, h, "publication-first", 2)
	equal(t, h, 1, "SELECT count(*) FROM mb_record_targets WHERE request_id='publication-first' AND id='new-r'")
	equal(t, h, 1, "SELECT count(*) FROM mb_analysis_targets WHERE request_id='publication-first' AND id='new-a'")
	equal(t, h, 1, "SELECT count(*) FROM mb_analyses WHERE book='c'")
}

func TestDeletionDatabaseFailureRollsBackFenceAndChecklist(t *testing.T) {
	h := setup(t)
	if _, err := h.pool.Exec(context.Background(), "ALTER TABLE mb_analysis_deletions ADD CONSTRAINT fail_fixture CHECK(request_id<>'bad')"); err != nil {
		t.Fatal(err)
	}

	err := h.run(deletion("bad"))
	var server *pgconn.PgError
	if !errors.As(err, &server) || server.Code != "23514" {
		t.Fatalf("expected actual DB constraint failure, got %v", err)
	}

	for _, table := range []string{"mb_deletions", "mb_record_targets", "mb_analysis_deletions", "mb_analysis_targets"} {
		equal(t, h, 0, "SELECT count(*) FROM "+table)
	}

	equal(t, h, 0, "SELECT generation FROM mb_books WHERE id='b'")
	equal(t, h, 0, "SELECT count(*) FROM mb_books WHERE id='b' AND blocked")
	if err := h.run(publish(target, 0, "recovered")); err != nil {
		t.Fatal(err)
	}
}

func TestModulePublicationFailureRollsBackBothParticipants(t *testing.T) {
	h := setup(t)
	if _, err := h.pool.Exec(context.Background(), "ALTER TABLE mb_analyses ADD CONSTRAINT fail_fixture CHECK(id<>'bad-a')"); err != nil {
		t.Fatal(err)
	}

	err := h.run(publish(target, 0, "bad"))
	var server *pgconn.PgError
	if !errors.As(err, &server) || server.Code != "23514" {
		t.Fatalf("expected analysis constraint failure, got %v", err)
	}

	equal(t, h, 0, "SELECT count(*) FROM mb_revisions WHERE id='bad-r'")
	equal(t, h, 0, "SELECT count(*) FROM mb_analyses WHERE id='bad-a'")
}

func TestOwnerParentAndGenerationAreCheckedInsideTransaction(t *testing.T) {
	h := setup(t)

	for _, tc := range []struct {
		name       string
		scope      rc.Target
		generation int64
		want       error
	}{
		{"owner", rc.Target{
			Actor:   "bob",
			Account: "a",
			Book:    "b",
		}, 0, rc.ErrDenied},
		{"parent", rc.Target{
			Actor:   "alice",
			Account: "a",
			Book:    "c",
		}, 0, rc.ErrDenied},
		{"generation", target, 9, rc.ErrStale},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := h.run(publish(tc.scope, tc.generation, tc.name)); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}

			equal(t, h, 0, "SELECT count(*) FROM mb_revisions WHERE id=$1", tc.name+"-r")
		})
	}
}

func TestRawOnlyGenerationDoesNotInvalidateBookResults(t *testing.T) {
	h := setup(t)
	if err := h.run(raw); err != nil {
		t.Fatal(err)
	}

	equal(t, h, 0, "SELECT generation FROM mb_books WHERE id='b'")
	equal(t, h, 1, "SELECT raw_generation FROM mb_books WHERE id='b' AND raw_deleted")
	equal(t, h, 1, "SELECT count(*) FROM mb_revisions WHERE id='r1'")
	equal(t, h, 1, "SELECT count(*) FROM mb_analyses WHERE id='a1'")
	if err := h.run(publish(target, 0, "after-raw")); err != nil {
		t.Fatalf("Raw generation invalidated Book publication: %v", err)
	}
}

func TestDeletionControlAllowsPurgeWhilePublicationRemainsBlocked(t *testing.T) {
	h := setup(t)
	if err := h.run(purge("missing")); !errors.Is(err, rc.ErrNoDeletion) {
		t.Fatalf("purge without request accepted: %v", err)
	}

	if err := h.run(deletion("delete")); err != nil {
		t.Fatal(err)
	}

	if err := h.run(purge("wrong")); !errors.Is(err, rc.ErrNoDeletion) {
		t.Fatalf("wrong deletion authority accepted: %v", err)
	}

	release := make(chan struct{})
	purgeJob := start(t, h, purge("delete"), release)
	ready(t, purgeJob)
	p := start(t, h, publish(target, 0, "after-delete"), nil)
	blocked(t, h, p, purgeJob)
	close(release)
	if err := finish(t, purgeJob); err != nil {
		t.Fatal(err)
	}

	if err := finish(t, p); !errors.Is(err, rc.ErrBlocked) {
		t.Fatalf("post-deletion publish accepted: %v", err)
	}

	if err := h.run(purge("delete")); err != nil {
		t.Fatalf("purge retry failed: %v", err)
	}

	equal(t, h, 0, "SELECT count(*) FROM mb_analyses WHERE book='b'")
	equal(t, h, 1, "SELECT count(*) FROM mb_analyses WHERE book='c'")
	equal(t, h, 1, "SELECT count(*) FROM mb_analysis_deletions WHERE purged")
	snapshot(t, h, "delete", 1)
}

func TestBoundModuleCapabilityCannotOutliveItsTransaction(t *testing.T) {
	h := setup(t)
	var saved ac.Publication
	if err := h.run(func(ctx context.Context, r tradingrecord.Bound, a analysis.Bound) error {
		saved = a.Publication
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	err := saved.Publish(context.Background(), ac.Target{
		Actor:   "alice",
		Account: "a",
		Book:    "b",
	}, 0, "escaped", "r1")
	if !errors.Is(err, txscope.ErrClosed) {
		t.Fatalf("expired module capability accepted: %v", err)
	}

	r := h.records.Bind(nil)
	if err := r.Publication.Publish(context.Background(), target, 0, "missing"); !errors.Is(err, txscope.ErrNoTx) {
		t.Fatalf("module capability fell back to pool: %v", err)
	}
}

func TestDeletionWinsDirectAnalysisPublication(t *testing.T) {
	h := setup(t)
	release := make(chan struct{})
	d := start(t, h, deletion("analysis-race"), release)
	ready(t, d)
	p := start(t, h, func(ctx context.Context, r tradingrecord.Bound, a analysis.Bound) error {
		return a.Publication.Publish(ctx, ac.Target{
			Actor:   "alice",
			Account: "a",
			Book:    "b",
		}, 0, "late-analysis", "r1")
	}, nil)
	blocked(t, h, p, d)
	close(release)
	if err := finish(t, d); err != nil {
		t.Fatal(err)
	}

	if err := finish(t, p); !errors.Is(err, rc.ErrBlocked) {
		t.Fatalf("direct analysis publication accepted after deletion: %v", err)
	}

	equal(t, h, 0, "SELECT count(*) FROM mb_analyses WHERE id='late-analysis'")
	snapshot(t, h, "analysis-race", 1)
}
