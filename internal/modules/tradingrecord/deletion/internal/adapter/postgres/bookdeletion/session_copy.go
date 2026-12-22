package bookdeletion

import (
	"context"
	"errors"
	"math"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (s *Store) PlanSessionCopy(ctx context.Context, lease bookdelete.Lease) (bookdelete.SessionCopyPlan, error) {
	plan, err := s.loadSessionCopy(ctx, lease)
	if err != nil {
		return bookdelete.SessionCopyPlan{}, err
	}
	plan.ExecuteBefore, err = s.cancellationExecutionWindow(ctx, lease)
	if err != nil {
		return bookdelete.SessionCopyPlan{}, err
	}
	return plan, nil
}

func (s *Store) FinishSessionCopy(ctx context.Context, lease bookdelete.Lease, sessionID int64, result bookdelete.CopyResult) error {
	if sessionID <= 0 || lease.Version == math.MaxInt64 ||
		(result != bookdelete.CopyAbsent && result != bookdelete.CopyPending) {
		return bookdelete.ErrIntegrity
	}
	plan, err := s.loadSessionCopy(ctx, lease)
	if err != nil {
		return err
	}
	if plan.SessionID != sessionID || (result == bookdelete.CopyAbsent && plan.HasCandidates) {
		return bookdelete.ErrIntegrity
	}

	return s.finishCopy(ctx, lease, "SESSION", strconv.FormatInt(sessionID, 10), "", result)
}

func (s *Store) loadSessionCopy(ctx context.Context, lease bookdelete.Lease) (bookdelete.SessionCopyPlan, error) {
	if err := s.requireReadCommitted(ctx); err != nil {
		return bookdelete.SessionCopyPlan{}, err
	}
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return bookdelete.SessionCopyPlan{}, unavailable(err)
	}
	parent, err := s.lockExecutionScope(ctx, lease)
	if err != nil {
		return bookdelete.SessionCopyPlan{}, err
	}
	if err := s.lockExecutionRequest(ctx, lease); err != nil {
		return bookdelete.SessionCopyPlan{}, err
	}
	if _, err := s.cancellationExecutionWindow(ctx, lease); err != nil {
		return bookdelete.SessionCopyPlan{}, err
	}

	var plan bookdelete.SessionCopyPlan
	var valid bool
	err = s.scope.Scan(ctx, s.pool, nextSessionCopy,
		[]any{lease.RequestID, int64(parent), lease.BookID, lease.OwnerID},
		&plan.SessionID, &valid, &plan.HasCandidates)
	if errors.Is(err, pgx.ErrNoRows) {
		return bookdelete.SessionCopyPlan{}, nil
	}
	if err != nil {
		return bookdelete.SessionCopyPlan{}, unavailable(err)
	}
	if !valid {
		return bookdelete.SessionCopyPlan{}, bookdelete.ErrIntegrity
	}
	return plan, nil
}

const nextSessionCopy = `
WITH pending AS (
    SELECT scope_id, artifact_role,
           CASE WHEN pg_input_is_valid(scope_id,'bigint') THEN scope_id::bigint END AS session_id
    FROM trading_deletion_copy_tasks
    WHERE request_id=$1 AND scope_type='SESSION' AND verified_at IS NULL
    ORDER BY scope_id, artifact_role LIMIT 1
)
SELECT COALESCE(p.session_id,0),
       (p.artifact_role='' AND p.session_id>0 AND p.scope_id=p.session_id::text
        AND w.account_id=$2 AND w.book_id=$3 AND s.owner_member_id=$4 AND s.trading_book_id=$3) IS TRUE,
       EXISTS (SELECT 1 FROM trading_raw_upload_candidates c WHERE c.import_session_id=p.session_id)
FROM pending p
LEFT JOIN trading_deletion_session_tasks w ON w.request_id=$1 AND w.session_id=p.session_id
LEFT JOIN trading_import_sessions s ON s.id=p.session_id`
