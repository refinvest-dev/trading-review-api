// Package postgres locks and reads the source of an Analysis Run.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookscope"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type Store struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func New(pool *pgxpool.Pool, scope *database.Scope) *Store { return &Store{pool: pool, scope: scope} }

// parents are the stored relations of a Revision. The locks that follow recheck them.
type parents struct {
	account ident.AccountID
	book    ident.BookID
	session int64
}

// LockSource locks the Account control, Account, Book and Session in that order. Database failures
// are returned as they are, so the admission transaction can classify them.
func (s *Store) LockSource(ctx context.Context, ownerID int64, revisionID string) (contract.Source, error) {
	if ownerID <= 0 || !canonicalUUID(revisionID) {
		return contract.Source{}, contract.ErrNotFound
	}

	found, err := s.discover(ctx, ownerID, revisionID)
	if err != nil {
		return contract.Source{}, err
	}

	source := contract.Source{RevisionID: revisionID, BookID: int64(found.book), SessionID: found.session}
	if source.BookDeletionGeneration, err = s.lockParents(ctx, ident.OwnerID(ownerID), found); err != nil {
		return contract.Source{}, err
	}
	if source.SessionDeletionGeneration, err = s.lockSession(ctx, ownerID, found); err != nil {
		return contract.Source{}, err
	}
	if err := s.readRevision(ctx, found, &source); err != nil {
		return contract.Source{}, err
	}

	return source, nil
}

func (s *Store) discover(ctx context.Context, ownerID int64, revisionID string) (parents, error) {
	var accountID, bookID, sessionID int64
	err := s.scope.Scan(ctx, s.pool, `
SELECT b.account_id,r.trading_book_id,r.import_session_id
FROM trading_ledger_revisions r JOIN trading_books b ON b.id=r.trading_book_id
WHERE r.id=$1::uuid AND b.owner_member_id=$2`,
		[]any{revisionID, ownerID}, &accountID, &bookID, &sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return parents{}, contract.ErrNotFound
	}
	if err != nil {
		return parents{}, err
	}

	return parents{account: ident.AccountID(accountID), book: ident.BookID(bookID), session: sessionID}, nil
}

// lockParents returns the Book deletion generation. Both parents have to be ACTIVE.
func (s *Store) lockParents(ctx context.Context, owner ident.OwnerID, found parents) (int64, error) {
	locks := bookscope.New(s.pool, s.scope)
	parent, err := locks.LockAccount(ctx, owner, found.account)
	if err != nil {
		return 0, parentError(err)
	}
	if parent.Status != lifecycle.Active {
		return 0, contract.ErrDeleted
	}

	child, err := locks.LockBook(ctx, owner, found.book)
	if err != nil {
		return 0, parentError(err)
	}
	if child.Status != lifecycle.Active {
		return 0, contract.ErrDeleted
	}

	return child.DeletionGeneration, nil
}

// A published Revision has its Book and Account, so a missing row without a tombstone is a fault.
func parentError(err error) error {
	switch {
	case errors.Is(err, bookscope.ErrTombstoned):
		return contract.ErrDeleted
	case errors.Is(err, bookscope.ErrAccountControlMissing), errors.Is(err, pgx.ErrNoRows):
		return contract.ErrIntegrity
	default:
		return err
	}
}

// lockSession returns the Session deletion generation. Deleting only the original files raises it
// without blocking the Revision.
func (s *Store) lockSession(ctx context.Context, ownerID int64, found parents) (int64, error) {
	var status string
	var pending bool
	var generation int64
	rowErr := s.scope.Scan(ctx, s.pool, `
SELECT status,deletion_pending,deletion_generation FROM trading_import_sessions
WHERE id=$1 AND owner_member_id=$2 AND trading_book_id=$3 FOR SHARE`,
		[]any{found.session, ownerID, int64(found.book)}, &status, &pending, &generation)
	if rowErr != nil && !errors.Is(rowErr, pgx.ErrNoRows) {
		return 0, rowErr
	}

	// A separate statement sees a tombstone committed while the row lock waited.
	var deleted bool
	if err := s.scope.Scan(ctx, s.pool, `SELECT EXISTS(SELECT 1 FROM trading_deleted_resources
WHERE owner_member_id=$1 AND target_type='TRADING_IMPORT_SESSION' AND target_id=$2)`,
		[]any{ownerID, found.session}, &deleted); err != nil {
		return 0, err
	}

	switch {
	case deleted || pending:
		return 0, contract.ErrDeleted
	case rowErr != nil || status != "ACCEPTED" || generation < 0:
		return 0, contract.ErrIntegrity
	}

	return generation, nil
}

func (s *Store) readRevision(ctx context.Context, found parents, source *contract.Source) error {
	var pin normalizationrun.ResultPin
	var quality pgtype.Text
	var hasSupplement bool
	var units, inputs pgtype.Int8
	err := s.scope.Scan(ctx, s.pool, `
SELECT r.ledger_content_hash,r.reconciliation_manifest_hash,r.quality_report_json->>'qualityStatus',
  r.result_schema_version,r.result_hash_specification_version,
  EXISTS(SELECT 1 FROM jsonb_array_elements(r.section_digests_json) d WHERE d->>'sectionType'=$4),
  (r.counts_json->>'reviewUnitCount')::bigint,
  (SELECT count(*) FROM trading_ledger_analytics_supplement x WHERE x.revision_id=r.id)
FROM trading_ledger_revisions r WHERE r.id=$1::uuid AND r.trading_book_id=$2 AND r.import_session_id=$3`,
		[]any{source.RevisionID, int64(found.book), found.session, normalizationrun.AnalyticsInputSupplement},
		&source.LedgerContentHash, &source.ManifestHash, &quality,
		&pin.SchemaVersion, &pin.HashSpecificationVersion, &hasSupplement, &units, &inputs)
	if errors.Is(err, pgx.ErrNoRows) {
		// Purged while the parent locks waited.
		return contract.ErrNotFound
	}
	if err != nil {
		return err
	}
	if !quality.Valid || !units.Valid {
		return contract.ErrIntegrity
	}

	source.QualityStatus = quality.String
	source.InputAvailable = pin == normalizationrun.ResultPinV2 && hasSupplement && inputs.Int64 == units.Int64

	return nil
}

// canonicalUUID accepts the one spelling the database returns, so a Revision has one identity.
func canonicalUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i := range len(value) {
		c := value[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
				return false
			}
		}
	}

	return true
}
