// Package postgres stores the input files and bindings of Analysis Runs.
package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/preparation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/adapter/postgres/runrow"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

var _ port.Store = (*Store)(nil)

var errRunChanged = errors.New("analysis run changed under its lock")

// Store uses one preparation transaction. Database failures are returned as they are, so the transaction
// owner can classify them.
type Store struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func New(pool *pgxpool.Pool, scope *database.Scope) *Store { return &Store{pool: pool, scope: scope} }

func (s *Store) Now(ctx context.Context) (time.Time, error) {
	var now time.Time
	err := s.scope.Scan(ctx, s.pool, `SELECT clock_timestamp()`, nil, &now)

	return now.UTC(), err
}

func (s *Store) LoadRun(ctx context.Context, runID int64) (domain.Run, bool, error) {
	return s.run(ctx, `id=$1`, runID)
}

func (s *Store) LockRun(ctx context.Context, runID int64) (domain.Run, bool, error) {
	return s.run(ctx, `id=$1 FOR UPDATE`, runID)
}

func (s *Store) run(ctx context.Context, where string, runID int64) (domain.Run, bool, error) {
	run, err := runrow.Scan(func(destinations ...any) error {
		return s.scope.Scan(ctx, s.pool, `SELECT `+runrow.Columns+` FROM trading_analysis_runs WHERE `+where,
			[]any{runID}, destinations...)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Run{}, false, nil
	}

	return run, err == nil, err
}

// Claimed locks the Dispatch and reports whether it still prepares under the claim, so a reclaim waits until
// this transaction ends.
func (s *Store) Claimed(ctx context.Context, claim contract.Claim) (bool, error) {
	var current bool
	err := s.scope.Scan(ctx, s.pool, `
SELECT status='PENDING' AND claim_epoch=$2 AND COALESCE(lease_nonce::text,'')=$3
  AND COALESCE(lease_until>clock_timestamp(),true)
FROM trading_analysis_dispatches WHERE run_id=$1 FOR UPDATE`,
		[]any{claim.RunID, claim.Epoch, claim.Nonce}, &current)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}

	return current, err
}

func (s *Store) LoadBinding(ctx context.Context, runID int64) (port.Binding, bool, error) {
	binding := port.Binding{RunID: runID}
	var identity string
	err := s.scope.Scan(ctx, s.pool, `
SELECT ledger_revision_id::text,ledger_reference_id,manifest_reference_id,input_identity_json,analysis_input_hash,
  capability_snapshot
FROM trading_analysis_input_bindings WHERE run_id=$1`, []any{runID},
		&binding.RevisionID, &binding.LedgerReferenceID, &binding.ManifestReferenceID, &identity,
		&binding.AnalysisInputHash, &binding.CapabilitySnapshot)
	if errors.Is(err, pgx.ErrNoRows) {
		return port.Binding{}, false, nil
	}
	if err != nil {
		return port.Binding{}, false, err
	}
	binding.InputIdentityJSON = []byte(identity)

	return binding, true, nil
}

func (s *Store) ListFiles(ctx context.Context, revisionID string) ([]port.File, error) {
	var files []port.File
	err := s.scope.ReadRows(ctx, s.pool, `
SELECT revision_id::text,role,media_type,byte_size,sha256,key_version,wrapped_dek
FROM trading_analysis_input_files WHERE revision_id=$1::uuid ORDER BY role`, []any{revisionID},
		func(rows pgx.Rows) error {
			for rows.Next() {
				var file port.File
				if err := rows.Scan(&file.RevisionID, &file.Role, &file.MediaType, &file.ByteSize, &file.SHA256,
					&file.KeyVersion, &file.WrappedDEK); err != nil {
					return err
				}
				files = append(files, file)
			}

			return nil
		})

	return files, err
}

func (s *Store) InsertFile(ctx context.Context, file port.File, at time.Time) error {
	_, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_analysis_input_files(revision_id,role,media_type,byte_size,sha256,key_version,wrapped_dek,
  created_at)
VALUES($1::uuid,$2,$3,$4,$5,$6,$7,$8)
ON CONFLICT(revision_id,role) DO NOTHING`,
		file.RevisionID, file.Role, file.MediaType, file.ByteSize, file.SHA256, file.KeyVersion, file.WrappedDEK, at)

	return err
}

func (s *Store) InsertBinding(ctx context.Context, binding port.Binding, at time.Time) (bool, error) {
	count, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_analysis_input_bindings(run_id,ledger_revision_id,ledger_reference_id,manifest_reference_id,
  input_identity_json,analysis_input_hash,capability_snapshot,bound_at,claim_epoch)
VALUES($1,$2::uuid,$3,$4,$5,$6,$7,$8,$9)
ON CONFLICT(run_id) DO NOTHING`,
		binding.RunID, binding.RevisionID, binding.LedgerReferenceID, binding.ManifestReferenceID,
		string(binding.InputIdentityJSON), binding.AnalysisInputHash, binding.CapabilitySnapshot, at,
		binding.ClaimEpoch)

	return count == 1, err
}

func (s *Store) UpdateRun(ctx context.Context, run domain.Run) error {
	count, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_analysis_runs SET version=$2,updated_at=$3 WHERE id=$1 AND version=$2-1`,
		run.ID, run.Version, run.UpdatedAt)
	if err != nil {
		return err
	}
	if count != 1 {
		return errRunChanged
	}

	return nil
}
