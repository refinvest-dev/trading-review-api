package postgres

import (
	"context"

	c "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/contract"
)

func (s *Store) SnapshotInputs(ctx context.Context, t c.Target, request string) error {
	// Constant SQL only. Fully consume each ordered row-lock CTE before the next level.
	levels := []struct{ kind, selection string }{
		{"session", "SELECT id FROM iq_sessions WHERE book=$1 ORDER BY id FOR UPDATE"},
		{
			"artifact",
			"SELECT a.id FROM iq_artifacts a JOIN iq_sessions s ON a.session=s.id WHERE s.book=$1 ORDER BY a.id FOR UPDATE OF a",
		},
		{"run", "SELECT id FROM iq_runs WHERE book=$1 ORDER BY id FOR UPDATE"},
		{
			"dispatch",
			"SELECT d.run_id AS id FROM iq_dispatch d JOIN iq_runs r ON d.run_id=r.id WHERE r.book=$1 ORDER BY d.run_id FOR UPDATE OF d",
		},
	}
	var counts [4]int64

	for i, level := range levels {
		if err := s.scope.Scan(
			ctx,
			s.pool,
			"WITH locked AS MATERIALIZED ("+level.selection+") SELECT count(*) FROM locked",
			[]any{t.Book},
			&counts[i],
		); err != nil {
			return err
		}
	}

	if err := s.write(
		ctx,
		"INSERT INTO iq_inventory(request_id,sessions,artifacts,runs,dispatches) VALUES($1,$2,$3,$4,$5)",
		request,
		counts[0],
		counts[1],
		counts[2],
		counts[3],
	); err != nil {
		return err
	}
	// Membership remains fixed under the parent fence; no object list enters Go heap.
	selections := []string{
		"SELECT id FROM iq_sessions WHERE book=$2",
		"SELECT a.id FROM iq_artifacts a JOIN iq_sessions s ON a.session=s.id WHERE s.book=$2",
		"SELECT id FROM iq_runs WHERE book=$2",
		"SELECT d.run_id AS id FROM iq_dispatch d JOIN iq_runs r ON d.run_id=r.id WHERE r.book=$2",
	}

	for i, selection := range selections {
		_, err := s.scope.Exec(
			ctx,
			s.pool,
			"INSERT INTO iq_targets(request_id,kind,id) SELECT $1,$3,selected.id FROM ("+selection+") selected",
			request,
			t.Book,
			levels[i].kind,
		)
		if err != nil {
			return err
		}
	}

	return nil
}
