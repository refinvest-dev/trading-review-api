package bookdeletion

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookscope"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
)

func (s *Store) PlanNormalization(ctx context.Context, lease bookdelete.Lease, limit int) (bookdelete.NormalizationPlan, error) {
	if err := s.requireReadCommitted(ctx); err != nil {
		return bookdelete.NormalizationPlan{}, err
	}

	parentID, err := s.lockPlanScope(ctx, lease)
	if err != nil {
		return bookdelete.NormalizationPlan{}, err
	}
	if err := s.lockPlanRequest(ctx, lease); err != nil {
		return bookdelete.NormalizationPlan{}, err
	}
	if err := s.checkPlanLease(ctx, lease); err != nil {
		return bookdelete.NormalizationPlan{}, err
	}

	targets, err := s.loadNormalizationTargets(ctx, lease, parentID, limit+1)
	if err != nil {
		return bookdelete.NormalizationPlan{}, err
	}
	if err := s.checkPlanLease(ctx, lease); err != nil {
		return bookdelete.NormalizationPlan{}, err
	}

	hasMore := len(targets) > limit
	if hasMore {
		targets = targets[:limit:limit]
	}
	return bookdelete.NormalizationPlan{
		RequestID: lease.RequestID, Generation: lease.Generation, Targets: targets, HasMore: hasMore,
	}, nil
}

// Discover the parent from the still-present Book. Recheck the identity after
// taking the same Account → Book locks used by admission.
func (s *Store) lockPlanScope(ctx context.Context, lease bookdelete.Lease) (account.ID, error) {
	var parentID account.ID
	err := s.scope.Scan(ctx, s.pool, `SELECT account_id FROM trading_books WHERE id=$1 AND owner_member_id=$2`,
		[]any{lease.BookID, lease.OwnerID}, &parentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, bookdelete.ErrPlanControl
	}
	if err != nil {
		return 0, unavailable(err)
	}

	owner, id := account.OwnerID(lease.OwnerID), book.ID(lease.BookID)
	locks := bookscope.New(s.pool, s.scope)
	parent, err := locks.LockAccount(ctx, owner, parentID)
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, bookscope.ErrTombstoned) {
		return 0, bookdelete.ErrPlanControl
	}
	if err != nil {
		return 0, unavailable(err)
	}
	if _, err := account.Restore(parent); err != nil {
		return 0, bookdelete.ErrIntegrity
	}
	if parent.Status != account.Active && parent.Status != account.Archived {
		return 0, bookdelete.ErrPlanControl
	}

	root, err := locks.LockBookRow(ctx, owner, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, bookdelete.ErrPlanControl
	}
	if err != nil {
		return 0, unavailable(err)
	}
	if root.AccountID != parentID || root.Venue != parent.Venue || root.ValidatePersistedMetadata() != nil {
		return 0, bookdelete.ErrIntegrity
	}
	if root.Status != account.DeletionPending || root.DeletionGeneration != lease.Generation {
		return 0, bookdelete.ErrPlanControl
	}

	return parentID, nil
}

func (s *Store) lockPlanRequest(ctx context.Context, lease bookdelete.Lease) error {
	var id int64
	err := s.scope.Scan(ctx, s.pool, `
SELECT id FROM trading_deletion_requests
WHERE id=$1 AND owner_member_id=$2 AND target_type='TRADING_BOOK' AND target_id=$3 FOR UPDATE`,
		[]any{lease.RequestID, lease.OwnerID, lease.BookID}, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		return bookdelete.ErrLeaseLost
	}
	if err != nil {
		return unavailable(err)
	}
	return nil
}

func (s *Store) checkPlanLease(ctx context.Context, lease bookdelete.Lease) error {
	var valid bool
	err := s.scope.Scan(ctx, s.pool, `SELECT EXISTS (
SELECT 1 FROM trading_deletion_requests r
WHERE `+bookLeaseIdentity+` AND r.state='CANCELLING_JOBS' AND r.execution_lease_expires_at>clock_timestamp()
AND `+bookExecutionCarrier+`)`, bookLeaseArguments(lease), &valid)
	if err != nil {
		return unavailable(err)
	}
	if !valid {
		return bookdelete.ErrLeaseLost
	}
	return nil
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
