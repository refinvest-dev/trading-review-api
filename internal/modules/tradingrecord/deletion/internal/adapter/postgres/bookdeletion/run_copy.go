package bookdeletion

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

const copyRetryDelay = 5 * time.Second

func (s *Store) PlanRunCopy(ctx context.Context, lease bookdelete.Lease) (bookdelete.RunCopyPlan, error) {
	runID, err := s.loadRunCopy(ctx, lease)
	if err != nil {
		return bookdelete.RunCopyPlan{}, err
	}

	executeBefore, err := s.cancellationExecutionWindow(ctx, lease)
	if err != nil || runID == "" {
		return bookdelete.RunCopyPlan{}, err
	}
	return bookdelete.RunCopyPlan{RunID: runID, ExecuteBefore: executeBefore}, nil
}

func (s *Store) FinishRunCopy(ctx context.Context, lease bookdelete.Lease, runID string, result bookdelete.CopyResult) error {
	if runID == "" || lease.Version == math.MaxInt64 ||
		(result != bookdelete.CopyAbsent && result != bookdelete.CopyPending) {
		return bookdelete.ErrIntegrity
	}

	current, err := s.loadRunCopy(ctx, lease)
	if err != nil {
		return err
	}
	if current != runID {
		return bookdelete.ErrIntegrity
	}

	return s.finishCopy(ctx, lease, "RUN", runID, "", result)
}

func (s *Store) finishCopy(ctx context.Context, lease bookdelete.Lease, scopeType, scopeID, artifactRole string, result bookdelete.CopyResult) error {
	var delay time.Duration
	if result == bookdelete.CopyPending {
		delay = copyRetryDelay
	}
	checkedAt, err := s.finishCancellationLease(ctx, lease, delay)
	if err != nil || result == bookdelete.CopyPending {
		return err
	}

	updated, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_deletion_copy_tasks SET verified_at=$3
WHERE request_id=$1 AND scope_type=$4 AND scope_id=$2 AND artifact_role=$5 AND verified_at IS NULL`,
		lease.RequestID, scopeID, checkedAt, scopeType, artifactRole)
	if err != nil {
		return unavailable(err)
	}
	if updated != 1 {
		return bookdelete.ErrIntegrity
	}
	return nil
}

func (s *Store) loadRunCopy(ctx context.Context, lease bookdelete.Lease) (string, error) {
	if err := s.requireReadCommitted(ctx); err != nil {
		return "", err
	}
	parentID, err := s.lockExecutionScope(ctx, lease)
	if err != nil {
		return "", err
	}
	if err := s.lockExecutionRequest(ctx, lease); err != nil {
		return "", err
	}
	if _, err := s.cancellationExecutionWindow(ctx, lease); err != nil {
		return "", err
	}

	var runID string
	var valid, ready bool
	err = s.scope.Scan(ctx, s.pool, nextRunCopy,
		[]any{lease.RequestID, int64(parentID), lease.BookID, lease.OwnerID}, &runID, &valid, &ready)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", unavailable(err)
	}
	if !valid {
		return "", bookdelete.ErrIntegrity
	}
	if !ready {
		return "", nil
	}
	return runID, nil
}

const nextRunCopy = `
WITH pending AS (
    SELECT scope_id, artifact_role,
           CASE WHEN scope_id ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
                THEN scope_id::uuid END AS run_id
    FROM trading_deletion_copy_tasks
    WHERE request_id=$1 AND scope_type='RUN' AND verified_at IS NULL
    ORDER BY scope_id, artifact_role LIMIT 1
)
SELECT p.scope_id,
       (p.artifact_role='' AND p.run_id<>'00000000-0000-0000-0000-000000000000'
        AND COALESCE(attempts.valid,false)) IS TRUE,
       COALESCE(attempts.ready,false)
FROM pending p
LEFT JOIN trading_normalization_runs n ON n.id=p.run_id
LEFT JOIN trading_deletion_session_tasks w ON w.request_id=$1 AND w.session_id=n.import_session_id
LEFT JOIN trading_import_sessions s ON s.id=n.import_session_id
CROSS JOIN LATERAL (
    SELECT bool_and((n.owner_member_id=$4 AND n.trading_book_id=$3
                     AND w.account_id=$2 AND w.book_id=$3
                     AND s.owner_member_id=$4 AND s.trading_book_id=$3
                     AND t.session_id=n.import_session_id
                     AND t.deletion_generation=n.deletion_generation) IS TRUE) AS valid,
           bool_and(t.verified_at IS NOT NULL) AS ready
    FROM trading_deletion_runtime_tasks t
    WHERE t.request_id=$1 AND t.run_id=p.run_id
) attempts`
