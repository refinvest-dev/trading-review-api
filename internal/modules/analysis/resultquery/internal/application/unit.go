package application

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/resultquery/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisreview"
)

func (s *Service) Units(ctx context.Context, q contract.UnitsQuery) (contract.UnitPage, error) {
	if q.OwnerID <= 0 || q.Page < 0 || q.Page > contract.MaxPage ||
		q.Size < 1 || q.Size > contract.MaxPageSize ||
		q.MetricID != "" && !slices.Contains(domain.MetricIDs(), q.MetricID) ||
		q.Role != "" && !slices.Contains(domain.MembershipRoles(), q.Role) {
		return contract.UnitPage{}, contract.ErrInvalidArgument
	}

	page := contract.UnitPage{Page: q.Page, Size: q.Size}
	err := s.withTx(ctx, func(ctx context.Context, reader port.Reader, record port.Record) error {
		run, _, err := find(ctx, reader, record.Access, q.OwnerID, q.RunID)
		if err != nil {
			return err
		}
		ids, total, err := reader.UnitIDs(ctx, run.ID, port.UnitSet{MetricID: q.MetricID, Role: q.Role},
			q.Page*int64(q.Size), q.Size)
		if err != nil {
			return err
		}
		units, err := unitsOf(ctx, record.Review, run, ids)
		if err != nil {
			return err
		}

		page.RunID, page.Items, page.Total = run.ID, units, total
		return nil
	})
	if err != nil {
		return contract.UnitPage{}, err
	}

	return page, nil
}

func (s *Service) Unit(ctx context.Context, q contract.UnitQuery) (contract.Unit, error) {
	if q.OwnerID <= 0 {
		return contract.Unit{}, contract.ErrInvalidArgument
	}

	var unit contract.Unit
	err := s.withTx(ctx, func(ctx context.Context, reader port.Reader, record port.Record) error {
		run, _, err := find(ctx, reader, record.Access, q.OwnerID, q.RunID)
		if err != nil {
			return err
		}
		if err := requireUnit(ctx, reader, run, q.UnitID); err != nil {
			return err
		}
		units, err := unitsOf(ctx, record.Review, run, []string{q.UnitID})
		if err != nil {
			return err
		}

		unit = units[0]
		return nil
	})
	if err != nil {
		return contract.Unit{}, err
	}

	return unit, nil
}

// requireUnit finds only a unit the result names.
func requireUnit(ctx context.Context, reader port.Reader, run domain.Run, unitID string) error {
	// A text the database cannot hold names no unit.
	if !utf8.ValidString(unitID) || strings.ContainsRune(unitID, 0) {
		return contract.ErrNotFound
	}
	named, err := reader.NamesUnit(ctx, run.ID, unitID)
	if err == nil && !named {
		err = contract.ErrNotFound
	}

	return err
}

// unitsOf reads the units a result names, in the order of ids. The Revision it was made from has all of them.
func unitsOf(
	ctx context.Context, review analysisreview.Reader, run domain.Run, ids []string,
) ([]contract.Unit, error) {
	if len(ids) == 0 {
		return []contract.Unit{}, nil
	}
	stored, err := review.ReviewUnits(ctx, run.OwnerID, run.RevisionID, ids)
	if err != nil {
		return nil, recordError(err)
	}
	if len(stored) != len(ids) {
		return nil, contract.ErrIntegrity
	}

	units := make([]contract.Unit, 0, len(ids))
	for _, unit := range stored {
		units = append(units, contract.Unit{
			RunID:                 run.ID,
			ID:                    unit.ID,
			Type:                  unit.Type,
			InstrumentID:          unit.InstrumentID,
			Direction:             unit.Direction,
			OpenedAt:              unit.OpenedAt,
			ClosedAt:              unit.ClosedAt,
			InitialQuantity:       (*contract.Quantity)(unit.InitialQuantity),
			InitialNotional:       (*contract.Money)(unit.InitialNotional),
			NetTradingPnl:         (*contract.Money)(unit.NetTradingPnl),
			OutcomeClassification: unit.OutcomeClassification,
			ReconstructionStatus:  unit.ReconstructionStatus,
			ReconciliationStatus:  unit.ReconciliationStatus,
			Capability:            unit.Capability,
			ExclusionReasons:      unit.ExclusionReasons,
		})
	}

	return units, nil
}
