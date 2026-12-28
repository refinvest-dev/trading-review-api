// Package application holds the LedgerRevision read use cases.
package application

import (
	"context"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ledgerrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ledgerread/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ledgerread/internal/port"
)

// WithReader runs fn with a Reader of one read transaction.
type WithReader func(ctx context.Context, fn func(context.Context, port.Reader) error) error

func NewGet(withTx WithReader) ledgerrevision.Get {
	return func(ctx context.Context, query ledgerrevision.Query) (ledgerrevision.Revision, error) {
		owner, ok := positiveID(query.OwnerID)
		if !ok || !ledgerrevision.ValidID(query.RevisionID) {
			return ledgerrevision.Revision{}, ledgerrevision.ErrInvalidArgument
		}

		var stored port.Stored
		err := withTx(ctx, func(ctx context.Context, reader port.Reader) error {
			var err error
			stored, err = reader.GetByID(ctx, ident.OwnerID(owner), query.RevisionID)
			return err
		})
		if err != nil {
			return ledgerrevision.Revision{}, err
		}
		if stored.Revision.ID != query.RevisionID {
			return ledgerrevision.Revision{}, ledgerrevision.ErrIntegrity
		}

		return complete(stored)
	}
}

// complete adds the derived values. A Revision that lacks what they need is an integrity failure; no value is
// filled in for it.
func complete(stored port.Stored) (ledgerrevision.Revision, error) {
	revision := stored.Revision
	period, observed := domain.ObservedPeriod(stored.Observations)
	completeness, decided := domain.CompletenessOf(stored.UnitStatuses)
	terms, pinned := domain.ReferencedTerms(stored.RecordInstruments, stored.Terms)
	if !observed || !decided || !pinned {
		return ledgerrevision.Revision{}, ledgerrevision.ErrIntegrity
	}

	revision.Coverage = ledgerrevision.Coverage{StartInclusive: period.Start, EndExclusive: period.End}
	revision.CoverageCompleteness = string(completeness)
	revision.Instruments = make([]ledgerrevision.Instrument, 0, len(terms))
	for _, term := range terms {
		revision.Instruments = append(revision.Instruments, ledgerrevision.Instrument{
			ID: term.InstrumentID, VenueSymbol: term.VenueSymbol, SettlementAsset: term.SettlementAsset,
			ContractMultiplier: term.ContractMultiplier, TermsVersion: term.Version,
		})
	}

	return revision, nil
}

func positiveID(value string) (int64, bool) {
	id, err := strconv.ParseInt(value, 10, 64)
	return id, err == nil && id > 0 && strconv.FormatInt(id, 10) == value
}
