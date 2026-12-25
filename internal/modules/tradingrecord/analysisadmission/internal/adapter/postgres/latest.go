package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
)

var _ contract.LatestAnalysis = (*Store)(nil)

// Latest reads what the locked Book points to.
func (s *Store) Latest(ctx context.Context, ownerID, bookID int64) (contract.Latest, error) {
	var latest contract.Latest
	err := s.scope.Scan(ctx, s.pool, `
SELECT COALESCE(latest_ledger_revision_id::text,''),COALESCE(latest_analysis_run_id,0) FROM trading_books
WHERE id=$1 AND owner_member_id=$2`, []any{bookID, ownerID}, &latest.RevisionID, &latest.RunID)
	if errors.Is(err, pgx.ErrNoRows) {
		return contract.Latest{}, contract.ErrIntegrity
	}

	return latest, err
}

func (s *Store) MoveLatest(ctx context.Context, ownerID, bookID int64, from contract.Latest, runID int64) error {
	moved, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_books SET latest_analysis_run_id=$3,version=version+1,
    updated_at=GREATEST(updated_at,statement_timestamp())
WHERE id=$1 AND owner_member_id=$2 AND COALESCE(latest_ledger_revision_id::text,'')=$4
    AND COALESCE(latest_analysis_run_id,0)=$5`, bookID, ownerID, runID, from.RevisionID, from.RunID)
	if err != nil {
		return err
	}
	if moved != 1 {
		return contract.ErrIntegrity
	}

	return nil
}
