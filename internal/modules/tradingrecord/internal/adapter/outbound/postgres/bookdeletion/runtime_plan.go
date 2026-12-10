package bookdeletion

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
)

func (s *Store) PlanNormalization(ctx context.Context, lease bookdelete.Lease, limit int) (bookdelete.NormalizationPlan, error) {
	if err := s.requireReadCommitted(ctx); err != nil {
		return bookdelete.NormalizationPlan{}, err
	}

	parentID, err := s.lockExecutionScope(ctx, lease)
	if err != nil {
		return bookdelete.NormalizationPlan{}, err
	}
	if err := s.lockExecutionRequest(ctx, lease); err != nil {
		return bookdelete.NormalizationPlan{}, err
	}
	if _, err := s.normalizationExecutionWindow(ctx, lease); err != nil {
		return bookdelete.NormalizationPlan{}, err
	}

	targets, err := s.loadNormalizationTargets(ctx, lease, parentID, limit+1)
	if err != nil {
		return bookdelete.NormalizationPlan{}, err
	}
	executeBefore, err := s.normalizationExecutionWindow(ctx, lease)
	if err != nil {
		return bookdelete.NormalizationPlan{}, err
	}

	hasMore := len(targets) > limit
	if hasMore {
		targets = targets[:limit:limit]
	}
	return bookdelete.NormalizationPlan{
		RequestID: lease.RequestID, Generation: lease.Generation, ExecuteBefore: executeBefore, Targets: targets, HasMore: hasMore,
	}, nil
}

func (s *Store) normalizationExecutionWindow(ctx context.Context, lease bookdelete.Lease) (time.Time, error) {
	var executeBefore time.Time
	var beforeDeadline bool
	err := s.scope.Scan(ctx, s.pool, executionDecisionTime+`
SELECT LEAST(r.execution_lease_expires_at,`+executionDeadline+`), `+beforeExecutionDeadline+`
FROM trading_deletion_requests r CROSS JOIN decision
WHERE `+bookLeaseIdentity+` AND r.state='CANCELLING_JOBS' AND r.execution_lease_expires_at>decision.at
AND `+bookExecutionCarrier, bookLeaseArguments(lease), &executeBefore, &beforeDeadline)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, bookdelete.ErrLeaseLost
	}
	if err != nil {
		return time.Time{}, unavailable(err)
	}
	if !beforeDeadline {
		return time.Time{}, bookdelete.ErrExecutionDeadline
	}
	return executeBefore, nil
}

func (s *Store) loadNormalizationTargets(
	ctx context.Context, lease bookdelete.Lease, parentID account.ID, limit int,
) ([]bookdelete.NormalizationTarget, error) {
	targets := make([]bookdelete.NormalizationTarget, 0, limit)
	err := s.scope.ReadRows(ctx, s.pool, normalizationTargets,
		[]any{lease.RequestID, limit, int64(parentID), lease.BookID, lease.OwnerID}, func(rows pgx.Rows) error {
			for rows.Next() {
				var target bookdelete.NormalizationTarget
				var sessionID *int64
				var valid bool
				err := rows.Scan(&target.RunID, &sessionID, &target.SourceDeletionGeneration, &valid)
				if err != nil {
					return err
				}
				if !valid || sessionID == nil || *sessionID <= 0 {
					return bookdelete.ErrIntegrity
				}

				target.SessionID = *sessionID
				targets = append(targets, target)
			}
			return nil
		})
	if errors.Is(err, bookdelete.ErrIntegrity) {
		return nil, bookdelete.ErrIntegrity
	}
	if err != nil {
		return nil, unavailable(err)
	}
	return targets, nil
}

// Group the captured attempts by immutable Run identity. Keep invalid or
// out-of-scope identities in the result so they cannot look like empty work.
const normalizationTargets = `
WITH pending AS (
    SELECT DISTINCT run_id FROM trading_deletion_runtime_tasks
    WHERE request_id=$1 AND verified_at IS NULL ORDER BY run_id LIMIT $2
), captured AS (
    SELECT p.run_id, min(t.session_id) AS session_id, min(t.deletion_generation) AS source_generation,
           (bool_and(t.session_id IS NOT NULL) AND min(t.session_id)=max(t.session_id)
            AND min(t.deletion_generation)=max(t.deletion_generation)) AS consistent
    FROM pending p
    JOIN trading_deletion_runtime_tasks t ON t.request_id=$1 AND t.run_id=p.run_id
    GROUP BY p.run_id
)
SELECT c.run_id::text,c.session_id,c.source_generation,
       (c.consistent AND c.source_generation>=0 AND c.run_id<>'00000000-0000-0000-0000-000000000000'
        AND w.account_id=$3 AND w.book_id=$4
        AND s.owner_member_id=$5 AND s.trading_book_id=$4
        AND n.import_session_id=c.session_id AND n.owner_member_id=$5 AND n.trading_book_id=$4
        AND n.deletion_generation=c.source_generation) IS TRUE
FROM captured c
LEFT JOIN trading_deletion_session_tasks w ON w.request_id=$1 AND w.session_id=c.session_id
LEFT JOIN trading_import_sessions s ON s.id=c.session_id
LEFT JOIN trading_normalization_runs n ON n.id=c.run_id
ORDER BY c.run_id`
