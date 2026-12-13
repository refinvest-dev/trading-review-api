package accountdeletion

import (
	"context"
	"errors"
	"math"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/deletionworkset"
)

func (s Store) planInternalRawObject(ctx context.Context, offered accountdelete.Lease) (bookdelete.RawObjectPlan, error) {
	lease, ready, err := s.lockInternalRawStorage(ctx, offered)
	if err != nil || !ready {
		return bookdelete.RawObjectPlan{}, err
	}
	if _, err := s.readInternalRawEvidence(ctx, lease.RequestID); err != nil {
		return bookdelete.RawObjectPlan{}, err
	}
	plan, err := s.nextInternalRawObject(ctx, lease.RequestID)
	if err != nil || plan.Target.ArtifactID == 0 {
		return plan, err
	}
	plan.ExecuteBefore, err = s.executionWindow(ctx, lease)
	if err != nil {
		return bookdelete.RawObjectPlan{}, err
	}
	return plan, nil
}

func (s Store) finishInternalRawObject(
	ctx context.Context, offered accountdelete.Lease, target bookdelete.RawObjectTarget, result bookdelete.CopyResult,
) error {
	if target.ArtifactID <= 0 || offered.Version == math.MaxInt64 ||
		(result != bookdelete.CopyPending && result != bookdelete.CopyAbsent) {
		return accountdelete.ErrIntegrity
	}

	lease, ready, err := s.lockInternalRawStorage(ctx, offered)
	if err != nil {
		return err
	}
	if !ready {
		return accountdelete.ErrIntegrity
	}
	if _, err := s.readInternalRawEvidence(ctx, lease.RequestID); err != nil {
		return err
	}
	plan, err := s.nextInternalRawObject(ctx, lease.RequestID)
	if err != nil {
		return err
	}
	if plan.Target != target || (result == bookdelete.CopyAbsent && !plan.Ready) {
		return accountdelete.ErrIntegrity
	}

	if result == bookdelete.CopyPending {
		_, err := s.yieldPrimaryLease(ctx, lease, copyRetryDelay)
		return err
	}
	at, err := s.yieldPrimaryLease(ctx, lease, 0)
	if err != nil {
		return err
	}
	updated, err := s.scope.Exec(ctx, s.pool, updateInternalRawObject,
		lease.RequestID, target.ArtifactID, target.SessionID, target.Role, target.ObjectKey, at)
	if err != nil {
		return unavailable(err)
	}
	if updated != 1 {
		return accountdelete.ErrIntegrity
	}
	return nil
}

func (s Store) verifyInternalRawStorage(
	ctx context.Context, offered accountdelete.Lease, verifyEmptyAnalysis accountdelete.VerifyEmptyAnalysis,
	verifyBook bookdelete.VerifyCompletedBook,
) (bookdelete.RawStorageResult, error) {
	const pending = bookdelete.RawStoragePending
	if verifyEmptyAnalysis == nil || verifyBook == nil {
		return pending, accountdelete.ErrInvalidArgument
	}
	lease, ready, err := s.lockInternalRawStorage(ctx, offered)
	if err != nil || !ready {
		return pending, err
	}

	evidence, err := s.readInternalRawEvidence(ctx, lease.RequestID)
	if err != nil || !evidence.ready {
		return pending, err
	}
	if err := verifyEmptyAnalysis(ctx, lease); err != nil {
		return pending, err
	}
	if err := s.requireInternalReprocessingAbsent(ctx, lease); err != nil {
		return pending, err
	}
	if err := s.verifyPrimaryBookDependencies(ctx, lease, verifyBook); err != nil {
		return pending, err
	}
	if _, err := s.executionWindow(ctx, lease); err != nil {
		return pending, err
	}
	if evidence.recorded {
		return bookdelete.RawStorageAlreadyRecorded, nil
	}
	if lease.Version == math.MaxInt64 {
		return pending, accountdelete.ErrIntegrity
	}

	at, err := s.yieldPrimaryLease(ctx, lease, 0)
	if err != nil {
		return pending, err
	}
	inserted, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_deletion_checkpoints (request_id,component,verified_at)
VALUES ($1,'RAW_OBJECTS',$2),($1,'RAW_KEYS',$2)`, lease.RequestID, at)
	if err != nil {
		return pending, unavailable(err)
	}
	if inserted != 2 {
		return pending, accountdelete.ErrIntegrity
	}
	return bookdelete.RawStorageRecorded, nil
}

func (s Store) lockInternalRawStorage(ctx context.Context, offered accountdelete.Lease) (accountdelete.Lease, bool, error) {
	if offered.Phase != accountdelete.PhasePurgingPrimary {
		return accountdelete.Lease{}, false, accountdelete.ErrInvalidArgument
	}
	lease, present, err := s.lockPrimaryLease(ctx, offered)
	if err != nil {
		return accountdelete.Lease{}, false, err
	}
	if !present {
		return accountdelete.Lease{}, false, accountdelete.ErrExecutionControl
	}
	if _, err := s.checkPrimaryCheckpoint(ctx, lease, present); err != nil {
		return accountdelete.Lease{}, false, err
	}
	state, err := s.internalBookPrimaryState(ctx, lease)
	if err != nil || !state.recorded {
		return lease, false, err
	}
	if err := s.verifyRetainedInternalPrimary(ctx, lease); err != nil {
		return accountdelete.Lease{}, false, err
	}
	return lease, true, nil
}

func (s Store) nextInternalRawObject(ctx context.Context, requestID int64) (bookdelete.RawObjectPlan, error) {
	var plan bookdelete.RawObjectPlan
	err := s.scope.Scan(ctx, s.pool, deletionworkset.NextRawObject, []any{requestID},
		&plan.Target.ArtifactID, &plan.Target.SessionID, &plan.Target.Role, &plan.Target.ObjectKey, &plan.Ready)
	if errors.Is(err, pgx.ErrNoRows) {
		return bookdelete.RawObjectPlan{}, nil
	}
	if err != nil {
		return bookdelete.RawObjectPlan{}, unavailable(err)
	}
	return plan, nil
}

type internalRawProof struct {
	ready    bool
	recorded bool
}

func (s Store) readInternalRawEvidence(ctx context.Context, requestID int64) (internalRawProof, error) {
	var proof internalRawProof
	var valid bool
	err := s.scope.Scan(ctx, s.pool, internalRawEvidence, []any{requestID}, &valid, &proof.ready, &proof.recorded)
	if err != nil {
		return internalRawProof{}, unavailable(err)
	}
	if !valid || (proof.recorded && !proof.ready) {
		return internalRawProof{}, accountdelete.ErrIntegrity
	}
	return proof, nil
}
