package modulebound_test

import (
	"context"
	"testing"

	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/analysis"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord"
	rc "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/contract"
)

func input(session string) rc.Input {
	return rc.Input{
		Target:    target,
		Session:   session,
		Artifacts: [2]rc.ArtifactPin{{ID: session + "-a"}, {ID: session + "-b"}},
	}
}

func setupInputs(t *testing.T) *harness {
	t.Helper()
	h := setup(t)
	if _, err := h.pool.Exec(context.Background(), inputSchema); err != nil {
		t.Fatal(err)
	}

	return h
}

func admit(in rc.Input, id string) action {
	return func(ctx context.Context, r tradingrecord.Bound, a analysis.Bound) error {
		return r.Importing.Admit(ctx, in, id)
	}
}

func finishInput(ticket rc.Ticket) action {
	return func(ctx context.Context, r tradingrecord.Bound, a analysis.Bound) error {
		return r.Execution.Finish(ctx, ticket)
	}
}

func claimAction(owner string, out chan<- rc.Ticket) action {
	return func(ctx context.Context, r tradingrecord.Bound, a analysis.Bound) error {
		ticket, ok, err := r.Dispatch.Claim(ctx, owner)
		if err != nil {
			return err
		}

		if !ok {
			return rc.ErrLeaseLost
		}

		out <- ticket
		return nil
	}
}

func claim(t *testing.T, h *harness, owner string) rc.Ticket {
	t.Helper()
	out := make(chan rc.Ticket, 1)
	if err := h.run(claimAction(owner, out)); err != nil {
		t.Fatal(err)
	}

	return <-out
}

func deleteInputs(request string) action {
	return func(ctx context.Context, r tradingrecord.Bound, a analysis.Bound) error {
		if err := deletion(request)(ctx, r, a); err != nil {
			return err
		}

		return r.Inventory.SnapshotDeletion(ctx, target, request)
	}
}

func admitTwo(t *testing.T, h *harness) {
	t.Helper()
	if err := h.run(admit(input("s1"), "job1")); err != nil {
		t.Fatal(err)
	}

	if err := h.run(admit(input("s2"), "job2")); err != nil {
		t.Fatal(err)
	}
}

func inputSnapshot(t *testing.T, h *harness, request string, sessions, artifacts, runs int64) {
	t.Helper()
	equal(t, h, sessions, "SELECT sessions FROM iq_inventory WHERE request_id=$1", request)
	equal(t, h, artifacts, "SELECT artifacts FROM iq_inventory WHERE request_id=$1", request)
	equal(t, h, runs, "SELECT runs FROM iq_inventory WHERE request_id=$1", request)
	equal(t, h, runs, "SELECT dispatches FROM iq_inventory WHERE request_id=$1", request)

	for _, item := range []struct {
		kind  string
		count int64
	}{{"session", sessions}, {"artifact", artifacts}, {"run", runs}, {"dispatch", runs}} {
		equal(t, h, item.count, "SELECT count(*) FROM iq_targets WHERE request_id=$1 AND kind=$2", request, item.kind)
	}
}

const inputSchema = `
CREATE TABLE iq_sessions(id text PRIMARY KEY,book text NOT NULL REFERENCES mb_books(id),blocked boolean NOT NULL DEFAULT false,generation bigint NOT NULL DEFAULT 0,active_run text);
CREATE TABLE iq_artifacts(id text PRIMARY KEY,session text NOT NULL REFERENCES iq_sessions(id),generation bigint NOT NULL DEFAULT 0,deleted boolean NOT NULL DEFAULT false,available_until timestamptz NOT NULL);
CREATE TABLE iq_runs(id text PRIMARY KEY,book text NOT NULL REFERENCES mb_books(id),session text NOT NULL REFERENCES iq_sessions(id),input jsonb NOT NULL,state text NOT NULL DEFAULT 'PENDING');
CREATE UNIQUE INDEX iq_one_active_run ON iq_runs(session) WHERE state='PENDING';
ALTER TABLE iq_sessions ADD FOREIGN KEY(active_run) REFERENCES iq_runs(id);
CREATE TABLE iq_dispatch(run_id text PRIMARY KEY REFERENCES iq_runs(id),state text NOT NULL DEFAULT 'READY',lease_owner text,attempt bigint NOT NULL DEFAULT 0,lease_expires timestamptz);
CREATE TABLE iq_grants(id text PRIMARY KEY,session text NOT NULL REFERENCES iq_sessions(id));
CREATE TABLE iq_inventory(request_id text PRIMARY KEY REFERENCES mb_deletions(id),sessions bigint NOT NULL,artifacts bigint NOT NULL,runs bigint NOT NULL,dispatches bigint NOT NULL);
CREATE TABLE iq_targets(request_id text NOT NULL REFERENCES iq_inventory(request_id),kind text NOT NULL,id text NOT NULL,PRIMARY KEY(request_id,kind,id));
INSERT INTO iq_sessions(id,book) VALUES('s1','b'),('s2','b'),('other','c');
INSERT INTO iq_artifacts(id,session,available_until) VALUES
('s1-a','s1',clock_timestamp()+interval '1 hour'),('s1-b','s1',clock_timestamp()+interval '1 hour'),
('s2-a','s2',clock_timestamp()+interval '1 hour'),('s2-b','s2',clock_timestamp()+interval '1 hour'),
('other-a','other',clock_timestamp()+interval '1 hour'),('other-b','other',clock_timestamp()+interval '1 hour');
`
