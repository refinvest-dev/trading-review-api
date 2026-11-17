package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"sort"

	"github.com/jackc/pgx/v5"
	c "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/contract"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/internal/port"
)

func (s *Store) LockInputs(ctx context.Context, in c.Input) (port.InputState, error) {
	var state port.InputState
	err := s.scope.Scan(
		ctx,
		s.pool,
		"SELECT blocked,generation,coalesce(active_run,'') FROM iq_sessions WHERE id=$1 AND book=$2 FOR UPDATE",
		[]any{in.Session, in.Target.Book},
		&state.Blocked,
		&state.Generation,
		&state.ActiveRun,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		err = c.ErrDenied
	}

	if err != nil {
		return state, err
	}

	order := []int{0, 1}
	sort.Slice(order, func(i, j int) bool { return in.Artifacts[order[i]].ID < in.Artifacts[order[j]].ID })

	for _, i := range order {
		a := &state.Artifacts[i]
		err = s.scope.Scan(
			ctx,
			s.pool,
			"SELECT generation,NOT deleted AND available_until>clock_timestamp() FROM iq_artifacts WHERE id=$1 AND session=$2 FOR UPDATE",
			[]any{in.Artifacts[i].ID, in.Session},
			&a.Generation,
			&a.Available,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			err = c.ErrDenied
		}

		if err != nil {
			return state, err
		}
	}

	return state, nil
}

func (s *Store) CreateSession(ctx context.Context, in c.Input) error {
	if err := s.write(ctx, "INSERT INTO iq_sessions(id,book) VALUES($1,$2)", in.Session, in.Target.Book); err != nil {
		return err
	}

	for _, a := range in.Artifacts {
		if err := s.write(
			ctx,
			"INSERT INTO iq_artifacts(id,session,available_until) VALUES($1,$2,clock_timestamp()+interval '1 hour')",
			a.ID,
			in.Session,
		); err != nil {
			return err
		}
	}

	return nil
}

func (s *Store) Admit(ctx context.Context, in c.Input, id string) error {
	data, err := json.Marshal(in)
	if err != nil {
		return err
	}

	if err = s.write(
		ctx,
		"INSERT INTO iq_runs(id,book,session,input) VALUES($1,$2,$3,$4::jsonb)",
		id,
		in.Target.Book,
		in.Session,
		data,
	); err != nil {
		return err
	}

	if err = s.write(ctx, "UPDATE iq_sessions SET active_run=$2 WHERE id=$1 AND active_run IS NULL", in.Session, id); err != nil {
		return err
	}

	return s.write(ctx, "INSERT INTO iq_dispatch(run_id) VALUES($1)", id)
}

func (s *Store) Grant(ctx context.Context, in c.Input, id string) error {
	return s.write(ctx, "INSERT INTO iq_grants(id,session) VALUES($1,$2)", id, in.Session)
}

func (s *Store) DeleteArtifact(ctx context.Context, in c.Input, id string) error {
	return s.write(
		ctx,
		"UPDATE iq_artifacts SET generation=generation+CASE WHEN deleted THEN 0 ELSE 1 END,deleted=true WHERE id=$1 AND session=$2",
		id,
		in.Session,
	)
}

func (s *Store) InvalidateSession(ctx context.Context, in c.Input) error {
	return s.write(
		ctx,
		"UPDATE iq_sessions SET blocked=true,generation=generation+1 WHERE id=$1 AND book=$2",
		in.Session,
		in.Target.Book,
	)
}

func (s *Store) LoadInput(ctx context.Context, run string) (c.Input, error) {
	var in c.Input
	var data []byte
	err := s.scope.Scan(ctx, s.pool, "SELECT input FROM iq_runs WHERE id=$1", []any{run}, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		err = c.ErrTicketMismatch
	}

	if err != nil {
		return in, err
	}

	err = json.Unmarshal(data, &in)
	return in, err
}

func (s *Store) Claim(ctx context.Context, owner string) (c.Ticket, bool, error) {
	var ticket c.Ticket
	err := s.scope.Scan(
		ctx,
		s.pool,
		`WITH candidate AS (
SELECT run_id FROM iq_dispatch WHERE state='READY' OR (state='CLAIMED' AND lease_expires<=clock_timestamp())
ORDER BY run_id LIMIT 1 FOR UPDATE SKIP LOCKED)
UPDATE iq_dispatch d SET state='CLAIMED',lease_owner=$1,attempt=d.attempt+1,lease_expires=clock_timestamp()+interval '30 seconds'
FROM candidate c WHERE d.run_id=c.run_id RETURNING d.run_id,d.lease_owner,d.attempt`,
		[]any{owner},
		&ticket.Run,
		&ticket.Owner,
		&ticket.Attempt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return ticket, false, nil
	}

	if err != nil {
		return ticket, false, err
	}

	ticket.Input, err = s.LoadInput(ctx, ticket.Run)
	return ticket, err == nil, err
}

func (s *Store) Finish(ctx context.Context, ticket c.Ticket) error {
	var state string
	var data []byte
	err := s.scope.Scan(ctx, s.pool, "SELECT state,input FROM iq_runs WHERE id=$1 FOR UPDATE", []any{ticket.Run}, &state, &data)
	if err != nil {
		return err
	}

	var in c.Input
	if err = json.Unmarshal(data, &in); err != nil {
		return err
	}

	if in != ticket.Input {
		return c.ErrTicketMismatch
	}

	if state != "PENDING" {
		return c.ErrLeaseLost
	}
	// Scope -> Session -> Artifact -> Run -> Dispatch. Final CAS uses DB clock.
	n, err := s.scope.Exec(ctx, s.pool, `UPDATE iq_dispatch SET state='DONE' WHERE run_id=$1 AND state='CLAIMED'
AND lease_owner=$2 AND attempt=$3 AND lease_expires>clock_timestamp()`, ticket.Run, ticket.Owner, ticket.Attempt)
	if err != nil {
		return err
	}

	if n != 1 {
		return c.ErrLeaseLost
	}

	if err = s.InsertRevision(ctx, in.Target, "norm-"+ticket.Run); err != nil {
		return err
	}

	if err = s.write(ctx, "UPDATE iq_runs SET state='COMPLETED' WHERE id=$1 AND state='PENDING'", ticket.Run); err != nil {
		return err
	}

	return s.write(ctx, "UPDATE iq_sessions SET active_run=NULL WHERE id=$1 AND active_run=$2", in.Session, ticket.Run)
}
