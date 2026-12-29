package delegation

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importretry"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ledgerrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

// outlivesRequest reports an error that stays the answer after the request has ended:
// a write that may have committed, and an upload body that missed its own deadline.
func outlivesRequest(err error) bool {
	return isAny(err,
		accountcreate.ErrOutcomeUnknown, accountdelete.ErrOutcomeUnknown,
		bookcreate.ErrOutcomeUnknown, bookdelete.ErrOutcomeUnknown,
		importcreate.ErrOutcomeUnknown, importvalidate.ErrOutcomeUnknown, importretry.ErrOutcomeUnknown,
		importartifact.ErrOutcomeUnknown, importartifact.ErrBodyDeadline,
		artifactdelete.ErrOutcomeUnknown, sessiondelete.ErrOutcomeUnknown,
	)
}

func authorityError(err error) error {
	return firstOf(err, owneradmission.ErrAuthorityUnavailable,
		context.Canceled, context.DeadlineExceeded, owneradmission.ErrMemberDenied, owneradmission.ErrAuthorityUnavailable)
}

// operationError hides what a read does not know. A write and the Analysis module classify their own errors.
func operationError(profile authority.Profile, err error) error {
	if err == nil || profile.IsWrite() || profile.IsAnalysis() {
		return err
	}

	switch profile {
	case authority.ImportSessionGetProfile, authority.ImportSessionListProfile:
		return importReadError(err)
	case authority.LedgerRevisionGetProfile, authority.LedgerRevisionListProfile:
		return firstOf(err, ledgerrevision.ErrIntegrity,
			context.Canceled, context.DeadlineExceeded, ledgerrevision.ErrInvalidArgument,
			ledgerrevision.ErrNotFound, ledgerrevision.ErrDeleted, ledgerrevision.ErrUnavailable)
	case authority.AccountListProfile:
		// An Account list names no resource that could be missing or deleted.
		if isAny(err, ownerquery.ErrNotFound, ownerquery.ErrDeleted) {
			return ownerquery.ErrUnavailable
		}
	}
	return firstOf(err, ownerquery.ErrUnavailable,
		context.Canceled, context.DeadlineExceeded,
		ownerquery.ErrInvalidArgument, ownerquery.ErrNotFound, ownerquery.ErrDeleted)
}

func importReadError(err error) error {
	if isAny(err, context.Canceled, context.DeadlineExceeded,
		importsession.ErrInvalidArgument, importsession.ErrNotFound, importsession.ErrDeleted, importsession.ErrUnavailable) {
		return err
	}
	return importsession.ErrIntegrity
}

func isAny(err error, kinds ...error) bool {
	return firstOf(err, nil, kinds...) != nil
}

// firstOf returns the first kind that err is, without its details, or other.
func firstOf(err, other error, kinds ...error) error {
	for _, kind := range kinds {
		if errors.Is(err, kind) {
			return kind
		}
	}
	return other
}
