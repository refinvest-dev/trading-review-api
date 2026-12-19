package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
)

type SessionParticipants struct {
	LockMemberAuthority func(context.Context, int64, int64) error
	Record              sessiondelete.Admission
	CaptureAnalysis     sessiondelete.CaptureInventory
	CaptureReprocessing sessiondelete.CaptureInventory
}

// RunSessionAdmission binds all participants to one transaction and returns after commit or rollback.
type RunSessionAdmission func(context.Context, func(context.Context, SessionParticipants) error) error

// AdmitAuthorizedSession checks replay and the live target before preparing an
// ID. First admission repeats every authority and scope check in its write Tx.
// A lost commit response is settled by looking the same key up once more.
func AdmitAuthorizedSession(
	ctx context.Context, withTx RunSessionAdmission, nextID func(context.Context) (int64, error),
	cmd sessiondelete.Command, revision int64,
) (sessiondelete.Receipt, error) {
	if err := cmd.Validate(); err != nil {
		return sessiondelete.Receipt{}, err
	}
	if revision <= 0 {
		return sessiondelete.Receipt{}, sessiondelete.ErrAuthorityUnavailable
	}

	receipt, err := admitSession(ctx, withTx, cmd, revision, 0)
	if errors.Is(err, sessiondelete.ErrIDRequired) {
		id, idErr := nextID(ctx)
		if idErr != nil {
			if errors.Is(idErr, context.Canceled) || errors.Is(idErr, context.DeadlineExceeded) {
				return sessiondelete.Receipt{}, idErr
			}
			return sessiondelete.Receipt{}, sessiondelete.ErrUnavailable
		}
		if id <= 0 {
			return sessiondelete.Receipt{}, sessiondelete.ErrIntegrity
		}
		receipt, err = admitSession(ctx, withTx, cmd, revision, id)
	}
	if errors.Is(err, sessiondelete.ErrOutcomeUnknown) {
		if saved, lookupErr := admitSession(ctx, withTx, cmd, revision, 0); lookupErr == nil {
			return saved, nil
		}
	}

	return receipt, err
}

// admitSession stores nothing new when requestID is zero.
func admitSession(ctx context.Context, withTx RunSessionAdmission, cmd sessiondelete.Command, revision, requestID int64) (sessiondelete.Receipt, error) {
	var receipt sessiondelete.Receipt
	err := withTx(ctx, func(ctx context.Context, participants SessionParticipants) error {
		if err := participants.LockMemberAuthority(ctx, cmd.OwnerID, revision); err != nil {
			return err
		}
		existing, err := participants.Record.Replay(ctx, cmd)
		if err != nil {
			return err
		}
		if existing != nil {
			receipt = *existing
			return nil
		}
		target, existing, err := participants.Record.LockTarget(ctx, cmd)
		if err != nil {
			return err
		}
		if existing != nil {
			receipt = *existing
			return nil
		}
		if requestID == 0 {
			return sessiondelete.ErrIDRequired
		}

		receipt, err = storeSession(ctx, participants, cmd, target, requestID)
		return err
	})
	if err != nil {
		return sessiondelete.Receipt{}, err
	}

	return receipt, nil
}

func storeSession(ctx context.Context, participants SessionParticipants, cmd sessiondelete.Command, target sessiondelete.Target, requestID int64) (sessiondelete.Receipt, error) {
	// Reprocessing is owned by Record. Acquire its inventory before participating through Analysis.
	reprocessing, err := participants.CaptureReprocessing(ctx, cmd.OwnerID, target)
	if err != nil {
		return sessiondelete.Receipt{}, err
	}
	analysis, err := participants.CaptureAnalysis(ctx, cmd.OwnerID, target)
	if err != nil {
		return sessiondelete.Receipt{}, err
	}
	if reprocessing.Count < 0 || analysis.Count < 0 || reprocessing.Persist == nil || analysis.Persist == nil {
		return sessiondelete.Receipt{}, sessiondelete.ErrIntegrity
	}

	counts := sessiondelete.RelatedCounts{AnalysisRuns: analysis.Count, ReprocessingRuns: reprocessing.Count}
	receipt, err := participants.Record.StoreNew(ctx, cmd, target, requestID, counts)
	if err != nil {
		return sessiondelete.Receipt{}, err
	}
	if err := reprocessing.Persist(ctx, receipt); err != nil {
		return sessiondelete.Receipt{}, err
	}
	if err := analysis.Persist(ctx, receipt); err != nil {
		return sessiondelete.Receipt{}, err
	}

	return receipt, nil
}
