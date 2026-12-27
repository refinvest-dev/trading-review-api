package postgres

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisreview"
)

// The allocations of a unit are not shown and can be most of its bytes.
const unitsSQL = `
SELECT u.review_unit_id,u.unit_json-'allocations'
FROM unnest($3::text[]) WITH ORDINALITY AS wanted(id,position)
JOIN trading_ledger_review_units u ON u.revision_id=$2::uuid AND u.review_unit_id=wanted.id
WHERE EXISTS (SELECT 1 FROM trading_ledger_revisions r
  JOIN trading_books b ON b.id=r.trading_book_id AND b.owner_member_id=$1 WHERE r.id=$2::uuid)
ORDER BY wanted.position`

func (r *Reader) ReviewUnits(ctx context.Context, ownerID int64, revisionID string, ids []string) (
	[]contract.ReviewUnit, error,
) {
	units := make([]contract.ReviewUnit, 0, len(ids))
	err := r.scope.ReadRows(ctx, r.pool, unitsSQL, []any{ownerID, revisionID, ids}, func(rows pgx.Rows) error {
		for rows.Next() {
			var id string
			var stored []byte
			if err := rows.Scan(&id, &stored); err != nil {
				return err
			}
			unit, err := decodeUnit(id, stored)
			if err != nil {
				return err
			}
			units = append(units, unit)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return units, nil
}

type unitRow struct {
	ID                    string       `json:"reviewUnitId"`
	Type                  string       `json:"type"`
	InstrumentID          string       `json:"instrumentId"`
	Direction             string       `json:"direction"`
	OpenedAt              *string      `json:"openedAt"`
	ClosedAt              *string      `json:"closedAt"`
	InitialQuantity       *quantityRow `json:"initialQuantity"`
	InitialNotional       *moneyRow    `json:"initialNotional"`
	NetTradingPnl         *moneyRow    `json:"netTradingPnl"`
	OutcomeClassification string       `json:"outcomeClassification"`
	ReconstructionStatus  string       `json:"reconstructionStatus"`
	ReconciliationStatus  string       `json:"reconciliationStatus"`
	Capability            []string     `json:"capability"`
	ExclusionReasons      []string     `json:"exclusionReasons"`
}

type quantityRow struct {
	Value       string `json:"value"`
	SourceScale *int64 `json:"sourceScale"`
}

type moneyRow struct {
	Amount      string `json:"amount"`
	Currency    string `json:"currency"`
	SourceScale *int64 `json:"sourceScale"`
}

// decodeUnit refuses a unit without a value every published unit has. It does not fill one in.
func decodeUnit(id string, stored []byte) (contract.ReviewUnit, error) {
	var row unitRow
	if json.Unmarshal(stored, &row) != nil || row.ID != id || row.Type == "" || row.InstrumentID == "" ||
		row.Direction == "" || row.OutcomeClassification == "" || row.ReconstructionStatus == "" ||
		row.ReconciliationStatus == "" || row.Capability == nil || row.ExclusionReasons == nil {
		return contract.ReviewUnit{}, contract.ErrIntegrity
	}

	unit := contract.ReviewUnit{
		ID:                    row.ID,
		Type:                  row.Type,
		InstrumentID:          row.InstrumentID,
		Direction:             row.Direction,
		OpenedAt:              row.OpenedAt,
		ClosedAt:              row.ClosedAt,
		OutcomeClassification: row.OutcomeClassification,
		ReconstructionStatus:  row.ReconstructionStatus,
		ReconciliationStatus:  row.ReconciliationStatus,
		Capability:            row.Capability,
		ExclusionReasons:      row.ExclusionReasons,
	}
	var err error
	if unit.InitialQuantity, err = quantity(row.InitialQuantity); err != nil {
		return contract.ReviewUnit{}, err
	}
	if unit.InitialNotional, err = money(row.InitialNotional); err != nil {
		return contract.ReviewUnit{}, err
	}
	if unit.NetTradingPnl, err = money(row.NetTradingPnl); err != nil {
		return contract.ReviewUnit{}, err
	}

	return unit, nil
}

func quantity(row *quantityRow) (*contract.Quantity, error) {
	if row == nil {
		return nil, nil
	}
	if row.Value == "" || !validScale(row.SourceScale) {
		return nil, contract.ErrIntegrity
	}

	return &contract.Quantity{Value: row.Value, SourceScale: *row.SourceScale}, nil
}

func money(row *moneyRow) (*contract.Money, error) {
	if row == nil {
		return nil, nil
	}
	if row.Amount == "" || row.Currency == "" || !validScale(row.SourceScale) {
		return nil, contract.ErrIntegrity
	}

	return &contract.Money{Amount: row.Amount, Currency: row.Currency, SourceScale: *row.SourceScale}, nil
}

func validScale(scale *int64) bool { return scale != nil && *scale >= 0 }
