package deletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
)

type AccountParticipants struct {
	LockMemberAuthority func(context.Context, int64, int64) error
	Record              accountdelete.Admission
	CaptureAnalysis     accountdelete.CaptureInventory
	CaptureReprocessing accountdelete.CaptureInventory
}

type RunAccountAdmission func(context.Context, func(context.Context, AccountParticipants) error) error

func AdmitAccount(ctx context.Context, withTx RunAccountAdmission, cmd accountdelete.Command, revision, requestID int64) (accountdelete.Receipt, error) {
	if err := validateAccountAdmission(cmd, revision); err != nil {
		return accountdelete.Receipt{}, err
	}

	var receipt accountdelete.Receipt
	err := withTx(ctx, func(ctx context.Context, participants AccountParticipants) error {
		var err error
		receipt, err = admitAccount(ctx, participants, cmd, revision, requestID)
		return err
	})
	if err != nil {
		return accountdelete.Receipt{}, err
	}

	return receipt, nil
}

func admitAccount(ctx context.Context, participants AccountParticipants, cmd accountdelete.Command, revision, requestID int64) (accountdelete.Receipt, error) {
	existing, target, err := prepareAccount(ctx, participants, cmd, revision)
	if err != nil {
		return accountdelete.Receipt{}, err
	}
	if existing != nil {
		return *existing, nil
	}

	if requestID <= 0 {
		return accountdelete.Receipt{}, accountdelete.ErrIntegrity
	}

	reprocessing, err := participants.CaptureReprocessing(ctx, cmd.OwnerID, target)
	if err != nil {
		return accountdelete.Receipt{}, err
	}
	analysis, err := participants.CaptureAnalysis(ctx, cmd.OwnerID, target)
	if err != nil {
		return accountdelete.Receipt{}, err
	}
	counts := accountdelete.RelatedCounts{AnalysisRuns: analysis.Count, ReprocessingRuns: reprocessing.Count}
	receipt, err := participants.Record.StoreNew(ctx, cmd, target, requestID, counts)
	if err != nil {
		return accountdelete.Receipt{}, err
	}

	if err := reprocessing.Persist(ctx, receipt); err != nil {
		return accountdelete.Receipt{}, err
	}
	if err := analysis.Persist(ctx, receipt); err != nil {
		return accountdelete.Receipt{}, err
	}

	return receipt, nil
}

func validateAccountAdmission(cmd accountdelete.Command, revision int64) error {
	if err := cmd.Validate(); err != nil {
		return err
	}
	if revision <= 0 {
		return accountdelete.ErrAuthorityUnavailable
	}
	return nil
}

func prepareAccount(ctx context.Context, participants AccountParticipants, cmd accountdelete.Command, revision int64) (*accountdelete.Receipt, accountdelete.Target, error) {
	if err := participants.LockMemberAuthority(ctx, cmd.OwnerID, revision); err != nil {
		return nil, accountdelete.Target{}, err
	}
	existing, err := participants.Record.Replay(ctx, cmd)
	if err != nil || existing != nil {
		return existing, accountdelete.Target{}, err
	}
	target, err := participants.Record.LockTarget(ctx, cmd)
	return nil, target, err
}
