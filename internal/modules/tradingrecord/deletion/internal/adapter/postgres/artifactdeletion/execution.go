package artifactdeletion

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookscope"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
)

type executionState struct {
	lease     artifactdelete.Lease
	deadline  time.Time
	sessionID int64
}

func (s *Store) ClaimExecution(ctx context.Context, leaseFor time.Duration) (*artifactdelete.Lease, error) {
	if leaseFor <= 0 || leaseFor%time.Millisecond != 0 {
		return nil, artifactdelete.ErrInvalidArgument
	}
	if err := s.requireReadCommitted(ctx); err != nil {
		return nil, err
	}

	var lease artifactdelete.Lease
	var token pgtype.UUID
	err := s.scope.Scan(ctx, s.pool, claimRawArtifactDeletion, []any{leaseFor.Milliseconds()},
		&lease.RequestID, &lease.OwnerID, &lease.AccountID, &lease.ArtifactID, &lease.Generation,
		&lease.Version, &lease.Phase, &token, &lease.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, storageError(err)
	}

	lease.Token = token.Bytes
	return &lease, nil
}

func (s *Store) BeginCancellation(ctx context.Context, offered artifactdelete.Lease) (artifactdelete.Lease, error) {
	if offered.Phase != artifactdelete.PhaseRequested {
		return artifactdelete.Lease{}, artifactdelete.ErrInvalidArgument
	}
	state, err := s.lockExecution(ctx, offered)
	if err != nil {
		return artifactdelete.Lease{}, err
	}
	if err := s.checkWindow(ctx, state); err != nil {
		return artifactdelete.Lease{}, err
	}

	current := state.lease
	alreadyStarted := current.Phase == artifactdelete.PhaseCancellingJobs && current.Version == offered.Version+1
	if !alreadyStarted && (current.Phase != offered.Phase || current.Version != offered.Version) {
		return artifactdelete.Lease{}, artifactdelete.ErrLeaseLost
	}
	if _, err := s.verifyNormalizationInventory(ctx, current.RequestID); err != nil {
		return artifactdelete.Lease{}, err
	}
	if alreadyStarted {
		// The original token can recover a committed transition after a lost reply.
		if err := s.checkWindow(ctx, state); err != nil {
			return artifactdelete.Lease{}, err
		}
		return current, nil
	}

	err = s.scope.Scan(ctx, s.pool, beginRawCancellation, leaseArguments(current), &current.Version, &current.Phase)
	if err != nil {
		return artifactdelete.Lease{}, s.writeExecutionError(ctx, state, err)
	}

	return current, nil
}

func (s *Store) DeferExecution(ctx context.Context, lease artifactdelete.Lease, delay time.Duration) (artifactdelete.DeferResult, error) {
	if delay <= 0 || delay%time.Millisecond != 0 {
		return artifactdelete.DeferResult{}, artifactdelete.ErrInvalidArgument
	}
	state, err := s.lockCurrentExecution(ctx, lease)
	if err != nil {
		return artifactdelete.DeferResult{}, err
	}

	_, result, err := s.yieldExecution(ctx, state, delay, true)
	return result, err
}

func (s *Store) lockCurrentExecution(ctx context.Context, offered artifactdelete.Lease) (executionState, error) {
	state, err := s.lockExecution(ctx, offered)
	if err != nil {
		return executionState{}, err
	}
	if state.lease.Version != offered.Version || state.lease.Phase != offered.Phase {
		return executionState{}, artifactdelete.ErrLeaseLost
	}

	return state, nil
}

func (s *Store) lockExecution(ctx context.Context, offered artifactdelete.Lease) (executionState, error) {
	if offered.RequestID <= 0 || offered.OwnerID <= 0 || offered.AccountID <= 0 || offered.ArtifactID <= 0 ||
		offered.Generation <= 0 || offered.Version < 0 || offered.Version == math.MaxInt64 || offered.Token == [16]byte{} {
		return executionState{}, artifactdelete.ErrInvalidArgument
	}
	if err := s.requireReadCommitted(ctx); err != nil {
		return executionState{}, err
	}

	// The retained parent identity remains useful after the live Book or Account
	// row is removed. A caller-selected control can never authorize a different request.
	locks := bookscope.New(s.pool, s.scope)
	if err := locks.LockAccountControl(ctx, ident.OwnerID(offered.OwnerID), ident.AccountID(offered.AccountID)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return executionState{}, artifactdelete.ErrExecutionControl
		}
		return executionState{}, storageError(err)
	}

	state := executionState{lease: offered}
	args := append(executionBinding(offered), offered.AccountID)
	err := s.scope.Scan(ctx, s.pool, lockRawArtifactExecution, args,
		&state.lease.Version, &state.lease.Phase, &state.lease.ExpiresAt, &state.deadline, &state.sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return executionState{}, artifactdelete.ErrLeaseLost
	}
	if err != nil {
		return executionState{}, storageError(err)
	}
	if state.lease.Version == math.MaxInt64 {
		return executionState{}, artifactdelete.ErrIntegrity
	}

	return state, nil
}

func (s *Store) checkWindow(ctx context.Context, state executionState) error {
	var now time.Time
	if err := s.scope.Scan(ctx, s.pool, "SELECT clock_timestamp()", nil, &now); err != nil {
		return storageError(err)
	}
	switch {
	case !now.Before(state.lease.ExpiresAt):
		return artifactdelete.ErrLeaseLost
	case !now.Before(state.deadline):
		return artifactdelete.ErrExecutionDeadline
	default:
		return nil
	}
}

func (s *Store) yieldExecution(ctx context.Context, state executionState, delay time.Duration, allowFailure bool) (time.Time, artifactdelete.DeferResult, error) {
	var decision time.Time
	var result artifactdelete.DeferResult
	err := s.scope.Scan(ctx, s.pool, yieldRawExecution,
		append(leaseArguments(state.lease), delay.Milliseconds(), allowFailure),
		&decision, &result.Failed, &result.NextAttemptAt)
	if err != nil {
		return time.Time{}, artifactdelete.DeferResult{}, s.writeExecutionError(ctx, state, err)
	}

	return decision, result, nil
}

func (s *Store) writeExecutionError(ctx context.Context, state executionState, err error) error {
	if !errors.Is(err, pgx.ErrNoRows) {
		return storageError(err)
	}
	if err := s.checkWindow(ctx, state); err != nil {
		return err
	}
	return artifactdelete.ErrLeaseLost
}

func executionBinding(lease artifactdelete.Lease) []any {
	return []any{lease.RequestID, lease.OwnerID, lease.ArtifactID, lease.Generation,
		pgtype.UUID{Bytes: lease.Token, Valid: true}}
}

func leaseArguments(lease artifactdelete.Lease) []any {
	return append(executionBinding(lease), lease.Version, lease.Phase)
}
