package sessiondeletion

import (
	"context"
	"errors"
	"math"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookscope"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

// LockTarget locks the Account control, Account, Book, Session and Artifacts in
// that order and settles which Revisions leave with the Session.
func (s *Store) LockTarget(ctx context.Context, cmd sessiondelete.Command) (sessiondelete.Target, int64, error) {
	target, err := s.discover(ctx, cmd)
	if err != nil {
		return sessiondelete.Target{}, 0, err
	}

	locks := bookscope.New(s.pool, s.scope)
	owner := ident.OwnerID(cmd.OwnerID)
	if err := locks.LockAccountControl(ctx, owner, ident.AccountID(target.AccountID)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sessiondelete.Target{}, 0, sessiondelete.ErrIntegrity
		}
		return sessiondelete.Target{}, 0, storageError(err)
	}

	// Another key may have admitted this Session while we waited for the control.
	original, err := s.FindOriginal(ctx, cmd)
	if err != nil || original != 0 {
		return sessiondelete.Target{}, original, err
	}

	if err := s.lockParents(ctx, locks, cmd, target); err != nil {
		return sessiondelete.Target{}, 0, err
	}
	if err := s.lockSession(ctx, cmd, &target); err != nil {
		return sessiondelete.Target{}, 0, err
	}
	if err := s.lockArtifacts(ctx, target); err != nil {
		return sessiondelete.Target{}, 0, err
	}
	if err := s.selectRevisions(ctx, &target); err != nil {
		return sessiondelete.Target{}, 0, err
	}

	return target, 0, nil
}

// discover follows the stored relations. The locks that follow recheck them.
func (s *Store) discover(ctx context.Context, cmd sessiondelete.Command) (sessiondelete.Target, error) {
	target := sessiondelete.Target{SessionID: cmd.SessionID}
	var accountID, bookOwner *int64
	err := s.scope.Scan(ctx, s.pool, `
SELECT i.trading_book_id,b.account_id,b.owner_member_id
FROM trading_import_sessions i LEFT JOIN trading_books b ON b.id=i.trading_book_id
WHERE i.id=$1 AND i.owner_member_id=$2`,
		[]any{cmd.SessionID, cmd.OwnerID}, &target.BookID, &accountID, &bookOwner)
	if errors.Is(err, pgx.ErrNoRows) {
		return sessiondelete.Target{}, s.missingSession(ctx, cmd)
	}
	if err != nil {
		return sessiondelete.Target{}, storageError(err)
	}
	if accountID == nil || bookOwner == nil || *bookOwner != cmd.OwnerID {
		return sessiondelete.Target{}, sessiondelete.ErrIntegrity
	}
	target.AccountID = *accountID

	return target, nil
}

// New admission needs both parents ACTIVE.
func (s *Store) lockParents(ctx context.Context, locks bookscope.Locks, cmd sessiondelete.Command, target sessiondelete.Target) error {
	owner := ident.OwnerID(cmd.OwnerID)
	parent, err := locks.LockAccountRow(ctx, owner, ident.AccountID(target.AccountID))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return storageError(err)
	}
	if checkErr := locks.CheckAccountTombstone(ctx, owner, ident.AccountID(target.AccountID)); checkErr != nil {
		return parentError(checkErr)
	}
	if err != nil {
		return sessiondelete.ErrIntegrity
	}
	if parent.Status != lifecycle.Active {
		return sessiondelete.ErrDeleted
	}

	row, err := locks.LockBook(ctx, owner, ident.BookID(target.BookID))
	if err != nil {
		return parentError(err)
	}
	if int64(row.AccountID) != target.AccountID {
		return sessiondelete.ErrIntegrity
	}
	if row.Status != lifecycle.Active {
		return sessiondelete.ErrDeleted
	}

	return nil
}

func (s *Store) lockSession(ctx context.Context, cmd sessiondelete.Command, target *sessiondelete.Target) error {
	var bookID int64
	var pending bool
	err := s.scope.Scan(ctx, s.pool, `
SELECT trading_book_id,deletion_pending,deletion_generation,version
FROM trading_import_sessions WHERE id=$1 AND owner_member_id=$2 FOR UPDATE`,
		[]any{cmd.SessionID, cmd.OwnerID}, &bookID, &pending, &target.Generation, &target.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return s.missingSession(ctx, cmd)
	}
	if err != nil {
		return storageError(err)
	}
	gone, err := s.tombstoned(ctx, cmd)
	if err != nil {
		return err
	}
	if gone || pending {
		return sessiondelete.ErrDeleted
	}
	if bookID != target.BookID || !incrementable(target.Generation) || !incrementable(target.Version) {
		return sessiondelete.ErrIntegrity
	}

	// A Run that already carries the next generation, or another scope, cannot be fenced.
	var inconsistent bool
	err = s.scope.Scan(ctx, s.pool, `
SELECT EXISTS (SELECT 1 FROM trading_normalization_runs
    WHERE import_session_id=$1 AND (deletion_generation>$2 OR trading_book_id<>$3 OR owner_member_id<>$4))`,
		[]any{cmd.SessionID, target.Generation, target.BookID, cmd.OwnerID}, &inconsistent)
	if err != nil {
		return storageError(err)
	}
	if inconsistent {
		return sessiondelete.ErrIntegrity
	}

	return nil
}

func (s *Store) lockArtifacts(ctx context.Context, target sessiondelete.Target) error {
	var invalid int64
	err := s.scope.Scan(ctx, s.pool, `
WITH locked AS (
    SELECT artifact_role,version FROM trading_source_artifacts
    WHERE import_session_id=$1 ORDER BY id FOR UPDATE
)
SELECT count(*) FROM locked
WHERE artifact_role NOT IN ('TRADE_HISTORY','POSITION_HISTORY') OR version<0 OR version=9223372036854775807`,
		[]any{target.SessionID}, &invalid)
	if err != nil {
		return storageError(err)
	}
	if invalid != 0 {
		return sessiondelete.ErrIntegrity
	}

	return nil
}

// selectRevisions takes the Revisions the Session published. A Revision of
// another Session that uses this Session's evidence rows can be neither left
// behind nor removed here, so nothing is stored.
func (s *Store) selectRevisions(ctx context.Context, target *sessiondelete.Target) error {
	var dependent bool
	err := s.scope.Scan(ctx, s.pool, dependentRevision, []any{target.SessionID, target.BookID}, &dependent)
	if err != nil {
		return storageError(err)
	}
	if dependent {
		return sessiondelete.ErrIntegrity
	}

	err = s.scope.Scan(ctx, s.pool, `
SELECT ARRAY(SELECT id::text FROM trading_ledger_revisions
    WHERE import_session_id=$1 AND trading_book_id=$2 ORDER BY id)`,
		[]any{target.SessionID, target.BookID}, &target.RevisionIDs)

	return storageError(err)
}

// Records are keyed by (book, record, evidence), so a shared recordId alone does
// not connect two Sessions. The schema has no Revision lineage column.
const dependentRevision = `
SELECT EXISTS (SELECT 1 FROM trading_ledger_revisions WHERE import_session_id=$1 AND trading_book_id<>$2)
    OR EXISTS (
        SELECT 1 FROM trading_source_evidence_snapshots e
        JOIN trading_records r ON r.trading_book_id=e.trading_book_id
            AND r.source_evidence_snapshot_id=e.snapshot_id
        JOIN trading_ledger_revision_records m ON m.trading_book_id=r.trading_book_id
            AND m.record_id=r.record_id AND m.source_evidence_snapshot_id=r.source_evidence_snapshot_id
        JOIN trading_ledger_revisions v ON v.id=m.revision_id
        WHERE e.trading_book_id=$2 AND e.import_session_id=$1 AND v.import_session_id<>$1
    )`

// missingSession covers a Session that a parent deletion already removed.
func (s *Store) missingSession(ctx context.Context, cmd sessiondelete.Command) error {
	gone, err := s.tombstoned(ctx, cmd)
	if err != nil {
		return err
	}
	if gone {
		return sessiondelete.ErrDeleted
	}

	return sessiondelete.ErrNotFound
}

func (s *Store) tombstoned(ctx context.Context, cmd sessiondelete.Command) (bool, error) {
	var exists bool
	err := s.scope.Scan(ctx, s.pool, `
SELECT EXISTS(SELECT 1 FROM trading_deleted_resources
    WHERE owner_member_id=$1 AND target_type='TRADING_IMPORT_SESSION' AND target_id=$2)`,
		[]any{cmd.OwnerID, cmd.SessionID}, &exists)

	return exists, storageError(err)
}

// The Session row references its Book, so a missing parent row is inconsistent.
func parentError(err error) error {
	switch {
	case errors.Is(err, bookscope.ErrTombstoned):
		return sessiondelete.ErrDeleted
	case errors.Is(err, pgx.ErrNoRows):
		return sessiondelete.ErrIntegrity
	default:
		return storageError(err)
	}
}

func incrementable(value int64) bool {
	return value >= 0 && value < math.MaxInt64
}
