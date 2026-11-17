package receiptstorage_test

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

var (
	errStaleProfile = errors.New("synthetic stale profile")
	errMaintenance  = errors.New("synthetic maintenance profile")
	errBlocked      = errors.New("synthetic blocked reservation")
	errStale        = errors.New("synthetic stale incarnation or CAS")
	errNotEligible  = errors.New("synthetic control or payload not eligible")
	errBound        = errors.New("synthetic page/control bound")
)

type fixtureKey struct {
	owner   int64
	op, tag string
	fence   int64
}

type store struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

type checkpoint func(string) error

func at(hook checkpoint, name string) error {
	if hook != nil {
		return hook(name)
	}

	return nil
}

func (s store) profile(ctx context.Context, expected int64, lock string) error {
	if lock != "SHARE" && lock != "KEY SHARE" {
		return errBound
	}

	var epoch int64
	var mode string
	if err := s.scope.Scan(ctx, s.pool, "SELECT epoch,mode FROM rs_profile WHERE id=1 FOR "+lock, nil, &epoch, &mode); err != nil {
		return err
	}

	if epoch != expected {
		return errStaleProfile
	}

	if mode != "ACTIVE" {
		return errMaintenance
	}

	return nil
}

func (s store) namespace(ctx context.Context, expected int64, key fixtureKey) error {
	if err := s.profile(ctx, expected, "SHARE"); err != nil {
		return err
	}

	_, err := s.scope.Exec(ctx, s.pool, "SELECT pg_advisory_xact_lock($1)", key.fence)
	return err
}

func (s store) lookup(ctx context.Context, epoch int64, key fixtureKey) (string, error) {
	var inc string
	err := s.scope.Scan(ctx, s.pool, "SELECT incarnation FROM rs_lookup WHERE epoch=$1 AND owner_id=$2 AND op=$3 AND tag=$4",
		[]any{epoch, key.owner, key.op, key.tag}, &inc)
	return inc, err
}

func (s store) locked(ctx context.Context, epoch int64, key fixtureKey, expected string) (string, int64, error) {
	if err := s.namespace(ctx, epoch, key); err != nil {
		return "", 0, err
	}

	inc, err := s.lookup(ctx, epoch, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", 0, errStale
	}

	if err != nil {
		return "", 0, err
	}

	if inc != expected {
		return "", 0, errStale
	}

	var mode string
	var version int64
	err = s.scope.Scan(ctx, s.pool, "SELECT mode,version FROM rs_slot WHERE incarnation=$1 AND owner_id=$2 AND op=$3 FOR UPDATE",
		[]any{inc, key.owner, key.op}, &mode, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", 0, errStale
	}

	return mode, version, err
}

// This models namespace/storage mechanics, not real admission or capsule equality.
func (s store) admit(ctx context.Context, epoch int64, key fixtureKey, newInc string) (string, error) {
	if err := s.namespace(ctx, epoch, key); err != nil {
		return "", err
	}

	inc, err := s.lookup(ctx, epoch, key) // Separate READ COMMITTED statement after the fence.
	if err == nil {
		var mode string
		if err = s.scope.Scan(ctx, s.pool, "SELECT mode FROM rs_slot WHERE incarnation=$1 FOR UPDATE", []any{inc}, &mode); err != nil {
			return "", err
		}

		if mode == "BLOCKED" {
			return "", errBlocked
		}

		return inc, nil
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}

	queries := []struct {
		sql  string
		args []any
	}{
		{
			"INSERT INTO rs_slot(incarnation,owner_id,op,mode,version) VALUES($1,$2,$3,'LIVE',1)",
			[]any{newInc, key.owner, key.op},
		},
		{"INSERT INTO rs_lookup VALUES($1,$2,$3,$4,$5)", []any{epoch, key.owner, key.op, key.tag, newInc}},
		{
			"INSERT INTO rs_ledger(incarnation,decision,run_ref,payload) VALUES($1,'ACCEPTED',$2,'synthetic')",
			[]any{newInc, "run:" + newInc},
		},
		{"INSERT INTO rs_diagnostic VALUES($1,'diagnostic','synthetic')", []any{newInc}},
		{"INSERT INTO rs_binding VALUES($1,'control',1,'LIVE')", []any{newInc}},
	}

	for _, q := range queries {
		if _, err = s.scope.Exec(ctx, s.pool, q.sql, q.args...); err != nil {
			return "", err
		}
	}

	return newInc, nil
}

// A write unit with explicit failure checkpoints, not a deletion use case.
func (s store) retire(
	ctx context.Context,
	key fixtureKey,
	inc string,
	expectedVersion int64,
	hook checkpoint,
) error {
	mode, _, err := s.locked(ctx, 1, key, inc)
	if err != nil {
		return err
	}

	if mode != "LIVE" {
		return errStale
	}

	if _, err = s.scope.Exec(ctx, s.pool, "DELETE FROM rs_diagnostic WHERE incarnation=$1", inc); err != nil {
		return err
	}

	if _, err = s.scope.Exec(ctx, s.pool, "DELETE FROM rs_ledger WHERE incarnation=$1", inc); err != nil {
		return err
	}

	if err = at(hook, "payload"); err != nil {
		return err
	}

	if _, err = s.scope.Exec(ctx, s.pool, "UPDATE rs_binding SET mode='BLOCK_ONLY' WHERE incarnation=$1", inc); err != nil {
		return err
	}

	n, err := s.scope.Exec(
		ctx,
		s.pool,
		"UPDATE rs_slot SET mode='BLOCKED',version=version+1,txid=txid_current() WHERE incarnation=$1 AND version=$2 AND mode='LIVE'",
		inc,
		expectedVersion,
	)
	if err != nil {
		return err
	}

	if n != 1 {
		return errStale
	}

	if err = at(hook, "cas"); err != nil {
		return err
	}

	if _, err = s.scope.Exec(ctx, s.pool, "INSERT INTO rs_work(id,incarnation) VALUES($1,$2)", "retire:"+inc, inc); err != nil {
		return err
	}

	return at(hook, "marker")
}

func (s store) release(
	ctx context.Context,
	key fixtureKey,
	inc string,
	expectedVersion int64,
	hook checkpoint,
) error {
	mode, _, err := s.locked(ctx, 1, key, inc)
	if err != nil {
		return err
	}

	if mode != "BLOCKED" {
		return errNotEligible
	}

	var controls []string
	// A bounded discovery only. Every current control is then locked/rechecked.
	if err = s.scope.Scan(ctx, s.pool, `SELECT COALESCE(array_agg(control_id ORDER BY control_id),ARRAY[]::text[])
 FROM (SELECT control_id FROM rs_binding WHERE incarnation=$1 ORDER BY control_id LIMIT 9) q`, []any{inc}, &controls); err != nil {
		return err
	}

	if len(controls) == 0 || len(controls) > 8 {
		return errBound
	}

	type authority struct {
		state                  string
		revision, wantRevision int64
		eligible               *time.Time
	}
	current := make([]authority, 0, len(controls))

	for _, id := range controls {
		var c authority
		if err = s.scope.Scan(
			ctx,
			s.pool,
			"SELECT state,revision,eligible_at FROM rs_control WHERE id=$1 FOR UPDATE",
			[]any{id},
			&c.state,
			&c.revision,
			&c.eligible,
		); err != nil {
			return err
		}

		if err = s.scope.Scan(
			ctx,
			s.pool,
			"SELECT anchor_revision FROM rs_binding WHERE incarnation=$1 AND control_id=$2 FOR UPDATE",
			[]any{inc, id},
			&c.wantRevision,
		); err != nil {
			return err
		}

		current = append(current, c)
	}

	var now time.Time
	if err = s.scope.Scan(ctx, s.pool, "SELECT clock_timestamp()", nil, &now); err != nil {
		return err
	}

	for _, c := range current {
		if c.state != "COMPLETED" || c.revision != c.wantRevision || c.eligible == nil || c.eligible.After(now) {
			return errNotEligible
		}
	}

	var payloads int64
	if err = s.scope.Scan(ctx, s.pool, `SELECT (SELECT count(*) FROM rs_ledger WHERE incarnation=$1)+
 (SELECT count(*) FROM rs_diagnostic WHERE incarnation=$1)`, []any{inc}, &payloads); err != nil {
		return err
	}

	if payloads != 0 {
		return errNotEligible
	}

	if _, err = s.scope.Exec(ctx, s.pool, "DELETE FROM rs_binding WHERE incarnation=$1", inc); err != nil {
		return err
	}

	if _, err = s.scope.Exec(ctx, s.pool, "DELETE FROM rs_lookup WHERE incarnation=$1", inc); err != nil {
		return err
	}

	if err = at(hook, "aliases"); err != nil {
		return err
	}

	n, err := s.scope.Exec(
		ctx,
		s.pool,
		"DELETE FROM rs_slot WHERE incarnation=$1 AND version=$2 AND mode='BLOCKED'",
		inc,
		expectedVersion,
	)
	if err != nil {
		return err
	}

	if n != 1 {
		return errStale
	}

	if err = at(hook, "slot"); err != nil {
		return err
	}

	if _, err = s.scope.Exec(ctx, s.pool, "INSERT INTO rs_work(id,incarnation) VALUES($1,$2)", "release:"+inc, inc); err != nil {
		return err
	}

	return at(hook, "marker")
}

// Transactional bounded Scan, not a new streaming Query/Rows API.
func (s store) page(ctx context.Context, after string, limit int) ([]string, error) {
	if limit < 1 || limit > 4 {
		return nil, errBound
	}

	var ids []string
	err := s.scope.Scan(
		ctx,
		s.pool,
		`SELECT COALESCE(array_agg(incarnation ORDER BY incarnation),ARRAY[]::text[])
 FROM (SELECT incarnation FROM rs_slot WHERE incarnation>$1 ORDER BY incarnation LIMIT $2) q`,
		[]any{after, limit},
		&ids,
	)
	return ids, err
}
