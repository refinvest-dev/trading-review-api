package postgres

import (
	"errors"
	"strings"
	"testing"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisreview"
)

const storedUnit = `{"reviewUnitId":"unit","type":"FUTURES_POSITION_EPISODE","instrumentId":"instrument",` +
	`"direction":"LONG","outcomeClassification":"WIN","reconstructionStatus":"COMPLETE",` +
	`"reconciliationStatus":"EXACT","capability":[],"exclusionReasons":[],` +
	`"initialQuantity":{"value":"2","sourceScale":0},"netTradingPnl":{"amount":"2","currency":"USDT","sourceScale":2}}`

// A stored unit that lost a value every published unit has is a fault, and is not shown without it.
func TestDecodeUnitFillsNothingIn(t *testing.T) {
	unit, err := decodeUnit("unit", []byte(storedUnit))
	if err != nil || unit.OpenedAt != nil || unit.InitialNotional != nil ||
		*unit.InitialQuantity != (contract.Quantity{Value: "2"}) ||
		*unit.NetTradingPnl != (contract.Money{Amount: "2", Currency: "USDT", SourceScale: 2}) {
		t.Fatalf("%+v %v", unit, err)
	}

	for _, value := range []string{
		`"unit"`, `"FUTURES_POSITION_EPISODE"`, `"instrument"`, `"LONG"`, `"WIN"`, `"COMPLETE"`, `"EXACT"`,
		`"capability":[]`, `"exclusionReasons":[]`, `"2"`, `"sourceScale":0`, `"amount":"2"`, `"USDT"`, `"sourceScale":2`,
	} {
		name, _, member := strings.Cut(value, ":")
		absent := `null`
		if member {
			absent = name + ":null"
		}
		stored := strings.Replace(storedUnit, value, absent, 1)
		if _, err := decodeUnit("unit", []byte(stored)); stored == storedUnit || !errors.Is(err, contract.ErrIntegrity) {
			t.Fatal(value, err)
		}
	}
	for _, stored := range []string{`[]`, strings.Replace(storedUnit, `"sourceScale":2`, `"sourceScale":-1`, 1)} {
		if _, err := decodeUnit("unit", []byte(stored)); !errors.Is(err, contract.ErrIntegrity) {
			t.Fatal(stored, err)
		}
	}
	if _, err := decodeUnit("other", []byte(storedUnit)); !errors.Is(err, contract.ErrIntegrity) {
		t.Fatal("a unit under another ID", err)
	}
}
