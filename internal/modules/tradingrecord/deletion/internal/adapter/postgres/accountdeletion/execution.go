package accountdeletion

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookscope"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func BindExecution(pool *pgxpool.Pool, scope *database.Scope, runs accountdelete.AnalysisRuns) accountdelete.Execution {
	s := Store{pool: pool, scope: scope, runs: runs}
	return accountdelete.Execution{
		Claim: s.claim, Plan: s.plan, Defer: s.deferExecution,
		NextCancellationBook:      s.nextCancellationBook,
		PlanInternalNormalization: s.planInternalNormalization, FinishInternalNormalization: s.finishInternalNormalization,
		PlanAnalysisRuntime: s.planAnalysisRuntime, FinishAnalysisRuntime: s.finishAnalysisRuntime,
		PlanTemporaryCopy: s.planTemporaryCopy, FinishTemporaryCopy: s.finishTemporaryCopy,
		VerifyTemporaryCopies: s.verifyTemporaryCopies, VerifyComputeRuntime: s.verifyComputeRuntime,
		BeginPrimaryPurge: s.beginPrimaryPurge, PurgePrimary: s.purgePrimary,
		PurgeInternalBookPrimary: s.purgeInternalBookPrimary,
		PlanInternalRawObject:    s.planInternalRawObject, FinishInternalRawObject: s.finishInternalRawObject,
		VerifyInternalRawStorage: s.verifyInternalRawStorage,
		VerifyInternalDerived:    s.verifyInternalDerived,
		BeginObjectPurge:         s.beginObjectPurge,
		Complete:                 s.complete,
	}
}

func (s Store) claim(ctx context.Context, leaseFor time.Duration) (*accountdelete.Lease, error) {
	if err := s.requireReadCommitted(ctx); err != nil {
		return nil, err
	}

	var lease accountdelete.Lease
	var token pgtype.UUID
	err := s.scope.Scan(ctx, s.pool, claimAccountDeletion, []any{leaseFor.Milliseconds()},
		&lease.RequestID, &lease.OwnerID, &lease.AccountID, &lease.Generation, &lease.Version,
		&lease.Phase, &token, &lease.ExpiresAt, &lease.DeadlineReached)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, unavailable(err)
	}

	lease.Token = token.Bytes
	return &lease, nil
}

func (s Store) lockLease(ctx context.Context, offered accountdelete.Lease) (accountdelete.Lease, error) {
	if err := s.lockAccountRoot(ctx, offered); err != nil {
		return accountdelete.Lease{}, err
	}
	return s.lockAccountRequest(ctx, offered)
}

func (s Store) lockAccountRoot(ctx context.Context, offered accountdelete.Lease) error {
	if err := s.lockAccountControl(ctx, offered); err != nil {
		return err
	}
	return s.lockLiveAccount(ctx, offered)
}

func (s Store) lockAccountControl(ctx context.Context, offered accountdelete.Lease) error {
	if err := s.requireReadCommitted(ctx); err != nil {
		return err
	}

	locks := bookscope.New(s.pool, s.scope)
	owner, id := ident.OwnerID(offered.OwnerID), ident.AccountID(offered.AccountID)
	if err := locks.LockAccountControl(ctx, owner, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return accountdelete.ErrExecutionControl
		}
		return unavailable(err)
	}
	return nil
}

func (s Store) lockLiveAccount(ctx context.Context, offered accountdelete.Lease) error {
	locks := bookscope.New(s.pool, s.scope)
	root, err := locks.LockAccountRow(ctx, ident.OwnerID(offered.OwnerID), ident.AccountID(offered.AccountID))
	if errors.Is(err, pgx.ErrNoRows) {
		return accountdelete.ErrExecutionControl
	}
	if err != nil {
		return unavailable(err)
	}
	if root.ValidatePersistedMetadata() != nil {
		return accountdelete.ErrIntegrity
	}
	if root.Status != lifecycle.DeletionPending || root.DeletionGeneration != offered.Generation {
		return accountdelete.ErrExecutionControl
	}
	return nil
}

func (s Store) lockAccountRequest(ctx context.Context, offered accountdelete.Lease) (accountdelete.Lease, error) {
	current := offered
	err := s.scope.Scan(ctx, s.pool, lockAccountExecution, accountLeaseBinding(offered),
		&current.Version, &current.Phase, &current.ExpiresAt)
	if err != nil {
		return accountdelete.Lease{}, leaseError(err)
	}
	return current, nil
}

func (s Store) executionWindow(ctx context.Context, lease accountdelete.Lease) (time.Time, error) {
	var until time.Time
	var beforeDeadline bool
	err := s.scope.Scan(ctx, s.pool, decisionTime+`
SELECT LEAST(r.execution_lease_expires_at,`+accountDeadline+`), `+accountDeadline+`>decision.at
FROM trading_deletion_requests r CROSS JOIN decision
WHERE `+leaseIdentity+` AND r.execution_lease_expires_at>decision.at`,
		accountLeaseIdentity(lease), &until, &beforeDeadline)
	if err != nil {
		return time.Time{}, leaseError(err)
	}
	if !beforeDeadline {
		return time.Time{}, accountdelete.ErrExecutionDeadline
	}
	return until, nil
}

func accountLeaseBinding(lease accountdelete.Lease) []any {
	token := pgtype.UUID{Bytes: lease.Token, Valid: true}
	return []any{lease.RequestID, lease.OwnerID, lease.AccountID, lease.Generation, token}
}

func accountLeaseIdentity(lease accountdelete.Lease) []any {
	return append(accountLeaseBinding(lease), lease.Version, lease.Phase)
}

func leaseError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return accountdelete.ErrLeaseLost
	}
	return unavailable(err)
}
