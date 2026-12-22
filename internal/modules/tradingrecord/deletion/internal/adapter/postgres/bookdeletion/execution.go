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
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

func (s *Store) Claim(ctx context.Context, leaseFor time.Duration) (*bookdelete.Lease, error) {
	if err := s.requireReadCommitted(ctx); err != nil {
		return nil, err
	}

	var lease bookdelete.Lease
	var token pgtype.UUID
	err := s.scope.Scan(ctx, s.pool, s.kind.claim, []any{leaseFor.Milliseconds()},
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
	err := s.scope.Scan(ctx, s.pool, s.kind.loadCheckpoints,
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
	err := locks.LockAccountControl(ctx, ident.OwnerID(lease.OwnerID), ident.AccountID(lease.AccountID))
	if errors.Is(err, pgx.ErrNoRows) {
		return bookdelete.ErrLeaseLost
	}
	if err != nil {
		return unavailable(err)
	}

	return nil
}

func (s *Store) lockExecutionScope(ctx context.Context, lease bookdelete.Lease) (ident.AccountID, error) {
	if err := s.lockExecutionControl(ctx, lease); err != nil {
		return 0, err
	}

	return s.kind.lockLive(ctx, s, lease)
}

// The Account control is already locked. Verify the live rows against the lease
// parent before taking the request lock and checking the rest of the lease.
func lockBookScope(ctx context.Context, s *Store, lease bookdelete.Lease) (ident.AccountID, error) {
	owner, id := ident.OwnerID(lease.OwnerID), ident.BookID(lease.BookID)
	parentID := ident.AccountID(lease.AccountID)
	locks := bookscope.New(s.pool, s.scope)
	parent, err := locks.LockAccountRow(ctx, owner, parentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, bookdelete.ErrExecutionControl
	}
	if err != nil {
		return 0, unavailable(err)
	}
	if _, err := account.Restore(parent); err != nil {
		return 0, bookdelete.ErrIntegrity
	}
	if err := s.checkExecutionParent(ctx, locks, parent, lease); err != nil {
		return 0, err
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
	if root.Status != lifecycle.DeletionPending || root.DeletionGeneration != lease.Generation {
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
	err := s.scope.Scan(ctx, s.pool, s.kind.lockRequest,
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
