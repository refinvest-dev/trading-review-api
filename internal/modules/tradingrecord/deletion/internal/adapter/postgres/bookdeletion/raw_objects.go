package bookdeletion

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/postgres/deletionworkset"
)

func (s *Store) PlanRawObject(ctx context.Context, lease bookdelete.Lease) (bookdelete.RawObjectPlan, error) {
	if err := s.lockRawStorage(ctx, lease); err != nil {
		return bookdelete.RawObjectPlan{}, err
	}
	plan, err := s.nextRawObject(ctx, lease)
	if err != nil || plan.Target.ArtifactID == 0 {
		return plan, err
	}

	plan.ExecuteBefore, err = s.rawStorageWindow(ctx, lease)
	if err != nil {
		return bookdelete.RawObjectPlan{}, err
	}

	return plan, nil
}

func (s *Store) FinishRawObject(ctx context.Context, lease bookdelete.Lease, target bookdelete.RawObjectTarget, result bookdelete.CopyResult) error {
	if target.ArtifactID <= 0 || lease.Version == math.MaxInt64 ||
		(result != bookdelete.CopyPending && result != bookdelete.CopyAbsent) {
		return bookdelete.ErrIntegrity
	}
	if err := s.lockRawStorage(ctx, lease); err != nil {
		return err
	}
	plan, err := s.nextRawObject(ctx, lease)
	if err != nil {
		return err
	}
	if plan.Target != target || (result == bookdelete.CopyAbsent && !plan.Ready) {
		return bookdelete.ErrIntegrity
	}

	if result == bookdelete.CopyPending {
		_, err := s.finishRawStorageLease(ctx, lease, copyRetryDelay)
		return err
	}

	at, err := s.finishRawStorageLease(ctx, lease, 0)
	if err != nil {
		return err
	}
	updated, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_deletion_object_tasks SET verified_at=$3
WHERE request_id=$1 AND artifact_id=$2 AND verified_at IS NULL`, lease.RequestID, target.ArtifactID, at)
	if err != nil {
		return unavailable(err)
	}
	if updated != 1 {
		return bookdelete.ErrIntegrity
	}

	return nil
}

func (s *Store) VerifyRawStorage(ctx context.Context, lease bookdelete.Lease) (bookdelete.RawStorageResult, error) {
	const pending = bookdelete.RawStoragePending
	if err := s.lockRawStorage(ctx, lease); err != nil {
		return pending, err
	}

	evidence, err := s.readRawStorageEvidence(ctx, lease.RequestID)
	if err != nil {
		return pending, err
	}
	if _, err := s.rawStorageWindow(ctx, lease); err != nil {
		return pending, err
	}

	if evidence.recorded() {
		return bookdelete.RawStorageAlreadyRecorded, nil
	}
	if !evidence.objectsAbsent || !evidence.keysAbsent {
		return pending, nil
	}
	if lease.Version == math.MaxInt64 {
		return pending, bookdelete.ErrIntegrity
	}

	at, err := s.finishRawStorageLease(ctx, lease, 0)
	if err != nil {
		return pending, err
	}
	if at.Before(evidence.lastProof) {
		return pending, bookdelete.ErrIntegrity
	}
	inserted, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_deletion_checkpoints(request_id,component,verified_at)
VALUES ($1,'RAW_OBJECTS',$2),($1,'RAW_KEYS',$2)`, lease.RequestID, at)
	if err != nil {
		return pending, unavailable(err)
	}
	if inserted != 2 {
		return pending, bookdelete.ErrIntegrity
	}

	return bookdelete.RawStorageRecorded, nil
}

type rawStorageProof struct {
	objectsAbsent bool
	keysAbsent    bool
	lastProof     time.Time
	objectsAt     *time.Time
	keysAt        *time.Time
}

func (p rawStorageProof) recorded() bool {
	return p.objectsAt != nil && p.keysAt != nil
}

func (s *Store) readRawStorageEvidence(ctx context.Context, requestID int64) (rawStorageProof, error) {
	var proof rawStorageProof
	var valid bool
	err := s.scope.Scan(ctx, s.pool, s.kind.rawEvidence, []any{requestID},
		&valid, &proof.objectsAbsent, &proof.keysAbsent, &proof.lastProof, &proof.objectsAt, &proof.keysAt)
	if err != nil {
		return rawStorageProof{}, unavailable(err)
	}

	hasCheckpoint := proof.objectsAt != nil || proof.keysAt != nil
	if !valid || (hasCheckpoint && (!proof.recorded() ||
		!proof.objectsAbsent || !proof.keysAbsent ||
		!proof.objectsAt.Equal(*proof.keysAt) || proof.objectsAt.Before(proof.lastProof))) {
		return rawStorageProof{}, bookdelete.ErrIntegrity
	}

	return proof, nil
}

func (s *Store) lockRawStorage(ctx context.Context, lease bookdelete.Lease) error {
	if err := s.requireReadCommitted(ctx); err != nil {
		return err
	}
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return unavailable(err)
	}
	if err := s.lockRetainedExecutionRequest(ctx, lease); err != nil {
		return err
	}
	if _, err := s.rawStorageWindow(ctx, lease); err != nil {
		return err
	}

	return s.verifyRetainedDerivedEvidence(ctx, lease.RequestID)
}

func (s *Store) verifyRetainedDerivedEvidence(ctx context.Context, requestID int64) error {
	var covered bool
	err := s.scope.Scan(ctx, s.pool, s.kind.derivedEvidence, []any{requestID}, &covered)
	if err != nil {
		return unavailable(err)
	}
	if !covered {
		return bookdelete.ErrIntegrity
	}

	return nil
}

func (s *Store) nextRawObject(ctx context.Context, lease bookdelete.Lease) (bookdelete.RawObjectPlan, error) {
	var plan bookdelete.RawObjectPlan
	err := s.scope.Scan(ctx, s.pool, deletionworkset.NextRawObject, []any{lease.RequestID},
		&plan.Target.ArtifactID, &plan.Target.SessionID, &plan.Target.Role, &plan.Target.ObjectKey, &plan.Ready)
	if errors.Is(err, pgx.ErrNoRows) {
		return bookdelete.RawObjectPlan{}, nil
	}
	if err != nil {
		return bookdelete.RawObjectPlan{}, unavailable(err)
	}

	return plan, nil
}

func (s *Store) rawStorageWindow(ctx context.Context, lease bookdelete.Lease) (time.Time, error) {
	var executeBefore time.Time
	var valid, beforeDeadline bool
	err := s.scope.Scan(ctx, s.pool, s.kind.rawWindow, bookLeaseArguments(lease),
		&executeBefore, &valid, &beforeDeadline)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, bookdelete.ErrLeaseLost
	}
	if err != nil {
		return time.Time{}, unavailable(err)
	}
	if !valid {
		return time.Time{}, bookdelete.ErrIntegrity
	}
	if !beforeDeadline {
		return time.Time{}, bookdelete.ErrExecutionDeadline
	}

	return executeBefore, nil
}

func (s *Store) finishRawStorageLease(ctx context.Context, lease bookdelete.Lease, delay time.Duration) (time.Time, error) {
	var at time.Time
	args := append(bookLeaseArguments(lease), int64(delay/time.Second))
	err := s.scope.Scan(ctx, s.pool, s.kind.finishRawStorage, args, &at)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := s.rawStorageWindow(ctx, lease); err != nil {
			return time.Time{}, err
		}
		return time.Time{}, bookdelete.ErrIntegrity
	}
	if err != nil {
		return time.Time{}, unavailable(err)
	}

	return at, nil
}
