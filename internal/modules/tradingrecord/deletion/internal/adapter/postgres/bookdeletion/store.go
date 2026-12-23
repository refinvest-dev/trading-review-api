package bookdeletion

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookscope"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// Store runs the Book deletion steps. Admission methods apply to a Book target
// only. The execution steps also serve an ImportSession under a Book, whose
// request uses the same workset tables, lease columns and phase order.
type Store struct {
	pool  *pgxpool.Pool
	scope *database.Scope
	kind  *kind
	// runs is set for the execution steps only.
	runs bookdelete.AnalysisRuns
}

var _ port.BookDeletionStore = (*Store)(nil)

func New(pool *pgxpool.Pool, scope *database.Scope) *Store {
	return &Store{pool: pool, scope: scope, kind: &bookKind}
}

// NewExecution runs the execution steps of a Book deletion.
func NewExecution(pool *pgxpool.Pool, scope *database.Scope, runs bookdelete.AnalysisRuns) *Store {
	return &Store{pool: pool, scope: scope, kind: &bookKind, runs: runs}
}

func (s *Store) LockExistingKey(ctx context.Context, owner ident.OwnerID, key string) (*port.BookDeletionMapping, error) {
	if err := s.requireReadCommitted(ctx); err != nil {
		return nil, err
	}

	var mapping port.BookDeletionMapping
	var id *int64
	err := s.scope.Scan(ctx, s.pool, `SELECT resource_id,payload_fingerprint FROM trading_idempotency
WHERE owner_member_id=$1 AND operation_id='deleteTradingBook' AND request_key=$2 FOR UPDATE`,
		[]any{int64(owner), key}, &id, &mapping.Fingerprint)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, unavailable(err)
	}
	if id == nil {
		return nil, bookdelete.ErrIntegrity
	}

	mapping.RequestID = *id
	return &mapping, nil
}

func (s *Store) LockTarget(ctx context.Context, owner ident.OwnerID, id ident.BookID) (bookdelete.Target, error) {
	if err := s.requireReadCommitted(ctx); err != nil {
		return bookdelete.Target{}, err
	}

	var accountID ident.AccountID
	err := s.scope.Scan(ctx, s.pool, `SELECT account_id FROM trading_books
WHERE id=$1 AND owner_member_id=$2`, []any{int64(id), int64(owner)}, &accountID)
	locks := bookscope.New(s.pool, s.scope)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := locks.CheckBookTombstone(ctx, owner, id); err != nil {
			return bookdelete.Target{}, lockError(err)
		}
		return bookdelete.Target{}, bookdelete.ErrNotFound
	}
	if err != nil {
		return bookdelete.Target{}, unavailable(err)
	}

	// Discovery is advisory. The established lock order revalidates both rows.
	parent, err := locks.LockAccount(ctx, owner, accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		// The owner-qualified Book FK prevents a live Book without its parent.
		// If the subtree disappeared while waiting, recheck the Book tombstone.
		if err := locks.CheckBookTombstone(ctx, owner, id); err != nil {
			return bookdelete.Target{}, lockError(err)
		}
		return bookdelete.Target{}, bookdelete.ErrNotFound
	}
	if err != nil {
		return bookdelete.Target{}, lockError(err)
	}

	row, err := locks.LockBook(ctx, owner, id)
	if err != nil {
		return bookdelete.Target{}, lockError(err)
	}
	if parent.ID != accountID || parent.Owner != owner || row.ID != id ||
		row.AccountID != parent.ID || row.Owner != owner || row.Venue != parent.Venue {
		return bookdelete.Target{}, bookdelete.ErrIntegrity
	}
	if parent.ValidatePersistedMetadata() != nil || row.ValidatePersistedMetadata() != nil {
		return bookdelete.Target{}, bookdelete.ErrIntegrity
	}
	if parent.Status == lifecycle.DeletionPending || parent.Status == lifecycle.DeletionFailed ||
		row.Status == lifecycle.DeletionPending || row.Status == lifecycle.DeletionFailed {
		return bookdelete.Target{}, bookdelete.ErrDeleted
	}

	return bookdelete.Target{
		AccountID: int64(parent.ID), BookID: int64(row.ID), Generation: row.DeletionGeneration,
	}, nil
}

func (s *Store) requireReadCommitted(ctx context.Context) error {
	var readCommitted bool
	err := s.scope.Scan(ctx, s.pool, `SELECT current_setting('transaction_isolation')='read committed'`, nil, &readCommitted)
	if err != nil {
		return unavailable(err)
	}
	if !readCommitted {
		return bookdelete.ErrUnavailable
	}
	return nil
}

func lockError(err error) error {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return bookdelete.ErrNotFound
	case errors.Is(err, bookscope.ErrTombstoned):
		return bookdelete.ErrDeleted
	default:
		return unavailable(err)
	}
}

func unavailable(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return bookdelete.ErrUnavailable
	}
}
