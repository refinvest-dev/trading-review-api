// Package postgres reads admitted Analysis Runs.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/runquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/adapter/postgres/runrow"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/runquery/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

var _ port.Reader = (*Reader)(nil)

// Reader uses the query transaction. Database failures are returned as they are, so the transaction
// owner can classify them.
type Reader struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func New(pool *pgxpool.Pool, scope *database.Scope) *Reader { return &Reader{pool: pool, scope: scope} }

func (r *Reader) RequireSnapshot(ctx context.Context) error {
	var isolation string
	if err := r.scope.Scan(ctx, r.pool, `SELECT current_setting('transaction_isolation')`, nil, &isolation); err != nil {
		return err
	}
	if isolation != "repeatable read" {
		return query.ErrUnavailable
	}

	return nil
}

func (r *Reader) FindByID(ctx context.Context, ownerID, runID int64) (domain.Run, bool, error) {
	run, err := runrow.Scan(func(destinations ...any) error {
		return r.scope.Scan(ctx, r.pool,
			`SELECT `+runrow.Columns+` FROM trading_analysis_runs WHERE id=$1 AND owner_member_id=$2`,
			[]any{runID, ownerID}, destinations...)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Run{}, false, nil
	}

	return run, err == nil, err
}

func (r *Reader) SessionIDsByBookID(ctx context.Context, ownerID, bookID int64) ([]int64, error) {
	var ids []int64
	err := r.scope.Scan(ctx, r.pool, `
SELECT coalesce(array_agg(DISTINCT import_session_id), '{}') FROM trading_analysis_runs
WHERE owner_member_id=$1 AND trading_book_id=$2`, []any{ownerID, bookID}, &ids)

	return ids, err
}

// visible is shared by the count and the page. A nil excluded list excludes nothing.
const visible = `FROM trading_analysis_runs
WHERE owner_member_id=$1 AND trading_book_id=$2 AND import_session_id <> ALL(coalesce($3::bigint[], '{}'))`

func (r *Reader) CountByBookID(ctx context.Context, ownerID, bookID int64, excluded []int64) (int64, error) {
	var total int64
	err := r.scope.Scan(ctx, r.pool, `SELECT count(*) `+visible, []any{ownerID, bookID, excluded}, &total)

	return total, err
}

func (r *Reader) ListByBookID(
	ctx context.Context, ownerID, bookID int64, excluded []int64, offset int64, limit int32,
) ([]domain.Run, error) {
	var runs []domain.Run
	err := r.scope.ReadRows(ctx, r.pool,
		`SELECT `+runrow.Columns+` `+visible+` ORDER BY created_at DESC, id LIMIT $4 OFFSET $5`,
		[]any{ownerID, bookID, excluded, limit, offset},
		func(rows pgx.Rows) error {
			for rows.Next() {
				run, err := runrow.Scan(rows.Scan)
				if err != nil {
					return err
				}
				runs = append(runs, run)
			}
			return nil
		})

	return runs, err
}

func (r *Reader) PublishedResultsByRunIDs(ctx context.Context, runIDs []int64) (map[int64]domain.PublishedResult, error) {
	results := make(map[int64]domain.PublishedResult, len(runIDs))
	err := r.scope.ReadRows(ctx, r.pool, runrow.PublishedResults, []any{runIDs}, func(rows pgx.Rows) error {
		for rows.Next() {
			runID, result, err := runrow.ScanPublishedResult(rows.Scan)
			if err != nil {
				return err
			}
			results[runID] = result
		}
		return nil
	})

	return results, err
}
