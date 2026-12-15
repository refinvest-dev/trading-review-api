package artifactdeletion

import (
	"context"
	"errors"
	"math"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookscope"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

func (s *Store) Resolve(ctx context.Context, cmd artifactdelete.Command) (persistence.RawArtifactDeletionTarget, *artifactdelete.Receipt, error) {
	var target persistence.RawArtifactDeletionTarget
	original, parent, err := s.findOriginal(ctx, cmd)
	if err != nil {
		return target, nil, err
	}

	if parent == 0 {
		// Before the first commit the live relationship locates the shared control.
		// A legacy receipt may predate capture of that relationship.
		err := s.scope.Scan(ctx, s.pool, `
SELECT b.account_id,b.id,i.id
FROM trading_source_artifacts a
JOIN trading_import_sessions i ON i.id=a.import_session_id
JOIN trading_books b ON b.id=i.trading_book_id AND b.owner_member_id=i.owner_member_id
WHERE a.id=$1 AND i.owner_member_id=$2`,
			[]any{cmd.ArtifactID, cmd.OwnerID}, &parent, &target.BookID, &target.SessionID)
		switch {
		case errors.Is(err, pgx.ErrNoRows) && original != 0:
			return s.existingReceipt(ctx, cmd, original)
		case errors.Is(err, pgx.ErrNoRows):
			return target, nil, s.missingTarget(ctx, cmd)
		case err != nil:
			return target, nil, storageError(err)
		}
	}
	target.AccountID = parent

	locks := bookscope.New(s.pool, s.scope)
	owner := account.OwnerID(cmd.OwnerID)
	if err := locks.LockAccountControl(ctx, owner, account.ID(parent)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return target, nil, artifactdelete.ErrIntegrity
		}
		return target, nil, storageError(err)
	}

	// Other keys may have admitted this target while we waited for the control row.
	original, retainedParent, err := s.findOriginal(ctx, cmd)
	if err != nil {
		return target, nil, err
	}
	if original != 0 {
		if retainedParent != 0 && retainedParent != parent {
			return target, nil, artifactdelete.ErrIntegrity
		}
		return s.existingReceipt(ctx, cmd, original)
	}

	if err := s.lockLiveTarget(ctx, locks, cmd, &target); err != nil {
		return persistence.RawArtifactDeletionTarget{}, nil, err
	}

	return target, nil, nil
}

func (s *Store) findOriginal(ctx context.Context, cmd artifactdelete.Command) (id, parent int64, err error) {
	var matches int64
	err = s.scope.Scan(ctx, s.pool, `
SELECT r.id,
       COALESCE((SELECT min(t.account_id) FROM trading_deletion_session_tasks t WHERE t.request_id=r.id),0),
       (SELECT count(*) FROM trading_deletion_session_tasks t WHERE t.request_id=r.id)
FROM trading_deletion_requests r
WHERE r.owner_member_id=$1 AND r.target_type='TRADING_SOURCE_ARTIFACT' AND r.target_id=$2
      AND r.remediation_of IS NULL`, []any{cmd.OwnerID, cmd.ArtifactID}, &id, &parent, &matches)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, storageError(err)
	}
	if id <= 0 || matches > 1 || (matches == 1 && parent <= 0) {
		return 0, 0, artifactdelete.ErrIntegrity
	}

	return id, parent, nil
}

func (s *Store) existingReceipt(ctx context.Context, cmd artifactdelete.Command, id int64) (persistence.RawArtifactDeletionTarget, *artifactdelete.Receipt, error) {
	receipt, err := s.LoadReceipt(ctx, cmd, id)
	if err != nil {
		return persistence.RawArtifactDeletionTarget{}, nil, err
	}
	return persistence.RawArtifactDeletionTarget{}, &receipt, nil
}

func (s *Store) lockLiveTarget(ctx context.Context, locks bookscope.Locks, cmd artifactdelete.Command, target *persistence.RawArtifactDeletionTarget) error {
	if target.SessionID <= 0 || target.BookID <= 0 || target.AccountID <= 0 {
		return artifactdelete.ErrIntegrity
	}

	owner := account.OwnerID(cmd.OwnerID)
	parent, err := locks.LockAccountRow(ctx, owner, account.ID(target.AccountID))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return storageError(err)
	}
	if err := locks.CheckAccountTombstone(ctx, owner, account.ID(target.AccountID)); err != nil {
		return guardError(err)
	}
	if err != nil {
		return artifactdelete.ErrNotFound
	}
	if parent.Status != account.Active {
		return artifactdelete.ErrDeleted
	}

	bookRow, err := locks.LockBook(ctx, owner, book.ID(target.BookID))
	if err != nil {
		return guardError(err)
	}
	if int64(bookRow.AccountID) != target.AccountID {
		return artifactdelete.ErrIntegrity
	}
	if bookRow.Status != account.Active {
		return artifactdelete.ErrDeleted
	}

	var retention string
	var pending bool
	err = s.scope.Scan(ctx, s.pool, `
SELECT i.status,i.deletion_pending,i.deletion_generation,i.version,i.active_normalization_run_id::text
FROM trading_import_sessions i
WHERE i.id=$1 AND i.trading_book_id=$2 AND i.owner_member_id=$3
FOR UPDATE`, []any{target.SessionID, target.BookID, cmd.OwnerID},
		&target.SessionStatus, &pending, &target.Generation, &target.SessionVersion, &target.ActiveRunID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return storageError(err)
	}
	gone, checkErr := s.hasTombstone(ctx, cmd.OwnerID, target.SessionID, "TRADING_IMPORT_SESSION")
	if checkErr != nil {
		return checkErr
	}
	if gone || pending {
		return artifactdelete.ErrDeleted
	}
	if err != nil {
		return s.missingTarget(ctx, cmd)
	}

	err = s.scope.Scan(ctx, s.pool, `
SELECT retention_status,artifact_role,object_key,version
FROM trading_source_artifacts WHERE id=$1 AND import_session_id=$2 FOR UPDATE`,
		[]any{cmd.ArtifactID, target.SessionID}, &retention, &target.Role, &target.ObjectKey, &target.ArtifactVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return s.missingTarget(ctx, cmd)
	}
	if err != nil {
		return storageError(err)
	}

	gone, err = s.hasTombstone(ctx, cmd.OwnerID, cmd.ArtifactID, "TRADING_SOURCE_ARTIFACT")
	if err != nil {
		return err
	}
	if gone || (retention != "ACTIVE" && retention != "RETENTION_SCHEDULED") {
		return artifactdelete.ErrDeleted
	}
	if !incrementable(target.Generation) || !incrementable(target.SessionVersion) ||
		!incrementable(target.ArtifactVersion) || !rawRole(target.Role) {
		return artifactdelete.ErrIntegrity
	}

	return nil
}

func (s *Store) missingTarget(ctx context.Context, cmd artifactdelete.Command) error {
	gone, err := s.hasTombstone(ctx, cmd.OwnerID, cmd.ArtifactID, "TRADING_SOURCE_ARTIFACT")
	if err != nil {
		return err
	}
	if gone {
		return artifactdelete.ErrDeleted
	}
	return artifactdelete.ErrNotFound
}

func (s *Store) hasTombstone(ctx context.Context, owner, target int64, kind string) (bool, error) {
	var exists bool
	err := s.scope.Scan(ctx, s.pool, `
SELECT EXISTS(SELECT 1 FROM trading_deleted_resources WHERE owner_member_id=$1 AND target_id=$2 AND target_type=$3)`,
		[]any{owner, target, kind}, &exists)

	return exists, storageError(err)
}

func guardError(err error) error {
	switch {
	case errors.Is(err, bookscope.ErrTombstoned):
		return artifactdelete.ErrDeleted
	case errors.Is(err, pgx.ErrNoRows):
		return artifactdelete.ErrNotFound
	default:
		return storageError(err)
	}
}

func rawRole(role string) bool {
	return role == "TRADE_HISTORY" || role == "POSITION_HISTORY"
}

func incrementable(value int64) bool {
	return value >= 0 && value < math.MaxInt64
}
