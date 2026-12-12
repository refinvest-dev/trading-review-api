package bookdeletion

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookscope"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
)

func (s *Store) Claim(ctx context.Context, leaseFor time.Duration) (*bookdelete.Lease, error) {
	if err := s.requireReadCommitted(ctx); err != nil {
		return nil, err
	}

	var lease bookdelete.Lease
	var token pgtype.UUID
	err := s.scope.Scan(ctx, s.pool, claimBookDeletion, []any{leaseFor.Milliseconds()},
		&lease.RequestID, &lease.OwnerID, &lease.AccountID, &lease.BookID, &lease.Generation, &lease.Version,
		&lease.Phase, &token, &lease.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, unavailable(err)
	}

	lease.Token = token.Bytes
	return &lease, nil
}

func (s *Store) LoadCheckpoints(ctx context.Context, lease bookdelete.Lease) ([]string, error) {
	if err := s.requireReadCommitted(ctx); err != nil {
		return nil, err
	}

	var components []string
	var invalidTime bool
	err := s.scope.Scan(ctx, s.pool, loadBookCheckpoints,
		bookLeaseArguments(lease), &components, &invalidTime)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, bookdelete.ErrLeaseLost
	}
	if err != nil {
		return nil, unavailable(err)
	}
	if invalidTime {
		return nil, bookdelete.ErrIntegrity
	}

	return components, nil
}

func (s *Store) lockExecutionControl(ctx context.Context, lease bookdelete.Lease) error {
	locks := bookscope.New(s.pool, s.scope)
	err := locks.LockAccountControl(ctx, account.OwnerID(lease.OwnerID), account.ID(lease.AccountID))
	if errors.Is(err, pgx.ErrNoRows) {
		return bookdelete.ErrLeaseLost
	}
	if err != nil {
		return unavailable(err)
	}

	return nil
}

func (s *Store) lockExecutionScope(ctx context.Context, lease bookdelete.Lease) (account.ID, error) {
	if err := s.lockExecutionControl(ctx, lease); err != nil {
		return 0, err
	}

	return s.lockLiveExecutionScope(ctx, lease)
}

// The Account control is already locked. Verify the live rows against the lease
// parent before taking the request lock and checking the rest of the lease.
func (s *Store) lockLiveExecutionScope(ctx context.Context, lease bookdelete.Lease) (account.ID, error) {
	owner, id := account.OwnerID(lease.OwnerID), book.ID(lease.BookID)
	parentID := account.ID(lease.AccountID)
	locks := bookscope.New(s.pool, s.scope)
	parent, err := locks.LockAccountRow(ctx, owner, parentID)
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, bookscope.ErrTombstoned) {
		return 0, bookdelete.ErrExecutionControl
	}
	if err != nil {
		return 0, unavailable(err)
	}
	if _, err := account.Restore(parent); err != nil {
		return 0, bookdelete.ErrIntegrity
	}
	if parent.Status != account.Active && parent.Status != account.Archived {
		return 0, bookdelete.ErrExecutionControl
	}

	root, err := locks.LockBookRow(ctx, owner, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, bookdelete.ErrExecutionControl
	}
	if err != nil {
		return 0, unavailable(err)
	}
	if root.AccountID != parentID || root.Venue != parent.Venue || root.ValidatePersistedMetadata() != nil {
		return 0, bookdelete.ErrIntegrity
	}
	if root.Status != account.DeletionPending || root.DeletionGeneration != lease.Generation {
		return 0, bookdelete.ErrExecutionControl
	}

	return parentID, nil
}

func (s *Store) lockRetainedExecutionRequest(ctx context.Context, lease bookdelete.Lease) error {
	if err := s.lockExecutionControl(ctx, lease); err != nil {
		return err
	}

	return s.lockExecutionRequest(ctx, lease)
}

// The Account control is already locked, along with any required live rows.
func (s *Store) lockExecutionRequest(ctx context.Context, lease bookdelete.Lease) error {
	var id int64
	err := s.scope.Scan(ctx, s.pool, `
SELECT r.id FROM trading_deletion_requests r
JOIN trading_book_deletion_parents p ON `+bookParentIdentity+`
WHERE r.id=$1 AND r.owner_member_id=$2 AND r.target_type='TRADING_BOOK' AND r.target_id=$3
  AND r.deletion_generation=$4 AND p.account_id=$5
FOR UPDATE OF r,p`,
		[]any{lease.RequestID, lease.OwnerID, lease.BookID, lease.Generation, lease.AccountID}, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		return bookdelete.ErrLeaseLost
	}
	if err != nil {
		return unavailable(err)
	}
	return nil
}

func bookLeaseArguments(lease bookdelete.Lease) []any {
	token := pgtype.UUID{Bytes: lease.Token, Valid: true}
	return []any{lease.RequestID, lease.OwnerID, lease.BookID, lease.Generation, lease.Version, lease.Phase, token, lease.AccountID}
}

const bookParentIdentity = `
    p.request_id=r.id AND p.owner_member_id=r.owner_member_id
    AND p.book_id=r.target_id AND p.deletion_generation=r.deletion_generation`

const bookLeaseBinding = `
    r.id=$1 AND r.owner_member_id=$2 AND r.target_id=$3 AND r.deletion_generation=$4
    AND r.execution_lease_token=$7
    AND EXISTS (SELECT 1 FROM trading_book_deletion_parents p
        JOIN trading_account_controls a ON a.account_id=p.account_id AND a.owner_member_id=p.owner_member_id
        WHERE ` + bookParentIdentity + ` AND p.account_id=$8)`

const bookLeaseIdentity = bookLeaseBinding + ` AND r.version=$5 AND r.state=$6`

// The Record-owned Reprocessing marker is written only by Go admission, in
// the same transaction as the Record workset and Analysis cleanup intent.
// It identifies the original carrier even after the Book row has been purged.
const bookExecutionCarrier = `
    r.target_type='TRADING_BOOK' AND r.requested_scope='BOOK_SUBTREE'
    AND r.state IN ('REQUESTED','CANCELLING_JOBS','PURGING_PRIMARY','PURGING_OBJECTS')
    AND r.execution_policy_version='DELETION_EXECUTION_V1'
    AND r.count_snapshot_status='REQUEST_TIME_SNAPSHOT' AND NOT r.legacy_coverage_unknown
    AND r.remediation_of IS NULL AND r.deletion_generation>0 AND r.account_count=0 AND r.book_count=1
    AND EXISTS (SELECT 1 FROM trading_deletion_worksets w WHERE w.request_id=r.id)
    AND EXISTS (SELECT 1 FROM trading_reprocessing_book_deletion_worksets w
        WHERE w.request_id=r.id AND w.owner_member_id=r.owner_member_id AND w.trading_book_id=r.target_id
          AND w.deletion_generation=r.deletion_generation AND w.run_count=r.reprocessing_run_count)
    AND EXISTS (SELECT 1 FROM trading_deleted_resources t
        WHERE t.owner_member_id=r.owner_member_id AND t.target_type=r.target_type AND t.target_id=r.target_id
          AND t.deletion_request_id=r.id)`

const claimBookDeletion = `
WITH candidate AS (
    SELECT r.id,p.account_id FROM trading_deletion_requests r
    JOIN trading_book_deletion_parents p ON ` + bookParentIdentity + `
    JOIN trading_account_controls a ON a.account_id=p.account_id AND a.owner_member_id=p.owner_member_id
    WHERE ` + bookExecutionCarrier + `
      AND (r.next_attempt_at<=statement_timestamp() OR ` + executionDeadline + `<=statement_timestamp())
      AND ((r.execution_lease_token IS NULL AND r.execution_lease_expires_at IS NULL)
        OR (r.execution_lease_token IS NOT NULL AND r.execution_lease_expires_at<=statement_timestamp()))
    ORDER BY r.next_attempt_at,r.requested_at,r.id
    LIMIT 1 FOR UPDATE OF r SKIP LOCKED
)
UPDATE trading_deletion_requests r
SET execution_lease_token=gen_random_uuid(),
    execution_lease_expires_at=clock_timestamp() + $1::bigint * interval '1 millisecond'
FROM candidate
WHERE r.id=candidate.id
RETURNING r.id,r.owner_member_id,candidate.account_id,r.target_id,r.deletion_generation,r.version,r.state,
          r.execution_lease_token,r.execution_lease_expires_at`

// One statement observes the current lease and its persisted progress in the
// same snapshot. A later mutation must recheck the fence in its own transaction.
const loadBookCheckpoints = `
SELECT ARRAY(SELECT c.component FROM trading_deletion_checkpoints c WHERE c.request_id=r.id ORDER BY c.component),
    EXISTS (SELECT 1 FROM trading_deletion_checkpoints c WHERE c.request_id=r.id
        AND (c.verified_at<r.requested_at OR c.verified_at>r.updated_at))
FROM trading_deletion_requests r
WHERE ` + bookLeaseIdentity + `
  AND r.execution_lease_expires_at>statement_timestamp()
  AND ` + bookExecutionCarrier
