package domain

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

// AnalyticsInputSupplementRows holds one row per review unit. The supplement itself is staged as a singleton with
// an empty array, as Core stores it. The rows section never appears in a section digest.
const AnalyticsInputSupplementRows = "ANALYTICS_INPUT_SUPPLEMENT_ROWS"

// The names of the supplement in the result document.
const (
	SupplementRootField = "analyticsInputSupplement"
	SupplementRowsField = "reviewUnitEngineInputs"
	supplementSchema    = "TRADING_ANALYTICS_INPUT_SUPPLEMENT_V1"
	// allocationEvidenceCount is the execution, the fee and the venue reported PnL of one allocation.
	allocationEvidenceCount = 3
)

var (
	supplementFields    = []string{"schemaVersion", SupplementRowsField}
	supplementRowFields = []string{"reviewUnitId", "evidenceRecordIds", "stableEpisodeTimeAvailable",
		"allocationEvidence"}
	allocationEvidenceFields = []string{"allocationId", "evidenceRecordIds", "allocatedFee", "allocatedReportedPnl"}
	moneyFields              = []string{"amount", "currency", "sourceScale"}
)

// SupplementStage is a stage that can also run the checks of the supplement against the other rows. A stage
// that cannot is refused for V2.
type SupplementStage interface {
	Stage
	// CheckSupplementReferences fails when the supplement and the other sections of the result disagree.
	CheckSupplementReferences() error
}

func supplementSection(section string) bool {
	return section == normalizationrun.AnalyticsInputSupplement || section == AnalyticsInputSupplementRows
}

func supplementRowIdentity(value any) (string, error) {
	row, _ := value.(map[string]any)
	identity, _ := row["reviewUnitId"].(string)
	if identity == "" {
		return "", resultError(SchemaUnsupported)
	}
	return identity, nil
}

// NextSupplementRow requires a row to follow the previous review unit in the received document and returns its
// identity. Storage loses that order, so it has to be judged while the payload is read.
func NextSupplementRow(previous string, value any) (string, error) {
	identity, err := supplementRowIdentity(value)
	if err != nil {
		return "", err
	}
	return identity, ascending(previous, identity)
}

// supplement checks the format of the staged supplement and then its references, and returns the singleton.
func (v verification) supplement() (map[string]any, error) {
	stage, ok := v.stage.(SupplementStage)
	if !ok {
		// Not a judgment about the data, so it carries no result code.
		return nil, errors.New("normalization result: stage cannot check the supplement")
	}
	singleton, err := v.singleton(normalizationrun.AnalyticsInputSupplement)
	if err != nil {
		return nil, err
	}
	rows, isArray := singleton[SupplementRowsField].([]any)
	if !exactly(singleton, supplementFields) || singleton["schemaVersion"] != supplementSchema || !isArray ||
		len(rows) != 0 {
		return nil, resultError(SchemaUnsupported)
	}
	err = v.stage.Visit(AnalyticsInputSupplementRows, func(row StagedItem) error {
		value, err := checkedRow(row)
		if err != nil {
			return err
		}
		return checkSupplementRow(value)
	})
	if err != nil {
		return nil, err
	}
	return singleton, stage.CheckSupplementReferences()
}

// checkSupplementRow applies every rule that one review unit's row can be judged by on its own.
func checkSupplementRow(value any) error {
	row, _ := value.(map[string]any)
	_, flagged := row["stableEpisodeTimeAvailable"].(bool)
	allocations, isArray := row["allocationEvidence"].([]any)
	if !exactly(row, supplementRowFields) || !flagged || !isArray {
		return resultError(SchemaUnsupported)
	}
	evidence, err := evidenceIDs(row["evidenceRecordIds"])
	if err != nil {
		return err
	}
	// allocated has every record of the unit, and tells whether an allocation names it.
	allocated := make(map[string]bool, len(evidence))
	for _, id := range evidence {
		allocated[id] = false
	}

	previous := ""
	for _, raw := range allocations {
		allocation, _ := raw.(map[string]any)
		id, _ := allocation["allocationId"].(string)
		if !exactly(allocation, allocationEvidenceFields) || id == "" {
			return resultError(SchemaUnsupported)
		}
		if err := ascending(previous, id); err != nil {
			return err
		}
		previous = id

		records, err := evidenceIDs(allocation["evidenceRecordIds"])
		if err != nil {
			return err
		}
		if len(records) != allocationEvidenceCount {
			return resultError(EvidenceInvalid)
		}
		for _, record := range records {
			if _, owned := allocated[record]; !owned {
				return resultError(EvidenceInvalid)
			}
			allocated[record] = true
		}
		for _, field := range []string{"allocatedFee", "allocatedReportedPnl"} {
			if err := checkMoney(allocation[field]); err != nil {
				return err
			}
		}
	}

	// The evidence read shows one record outside the allocations (ADR-108). The checks against the other rows
	// require it to be a position summary.
	outside := 0
	for _, named := range allocated {
		if !named {
			outside++
		}
	}
	if outside > 1 {
		return resultError(EvidenceInvalid)
	}
	return nil
}

// evidenceIDs reads a non-empty array of record IDs in strictly ascending order.
func evidenceIDs(value any) ([]string, error) {
	items, _ := value.([]any)
	if len(items) == 0 {
		return nil, resultError(SchemaUnsupported)
	}
	ids := make([]string, len(items))
	previous := ""
	for i, raw := range items {
		id, _ := raw.(string)
		if id == "" {
			return nil, resultError(SchemaUnsupported)
		}
		if err := ascending(previous, id); err != nil {
			return nil, err
		}
		ids[i], previous = id, id
	}
	return ids, nil
}

// ascending requires next to follow previous in UTF-16 order. An empty previous starts the order.
func ascending(previous, next string) error {
	if previous == "" {
		return nil
	}
	switch order := canonicaljson.CompareUTF16(previous, next); {
	case order == 0:
		return resultError(ItemConflict)
	case order > 0:
		return resultError(SchemaUnsupported)
	}
	return nil
}

// checkMoney accepts only a canonical amount that its source scale can express. A missing value is not zero.
func checkMoney(value any) error {
	money, _ := value.(map[string]any)
	amount, isText := money["amount"].(string)
	currency, _ := money["currency"].(string)
	scale, isNumber := money["sourceScale"].(json.Number)
	if !exactly(money, moneyFields) || !isText || currency == "" || !isNumber || !canonicaljson.IsInteger(string(scale)) {
		return resultError(SchemaUnsupported)
	}
	canonicalAmount, err := canonicalDecimal(amount)
	if err != nil || canonicalAmount != amount {
		return resultError(SchemaUnsupported)
	}
	places, err := strconv.ParseUint(string(scale), 10, 64)
	_, fraction, _ := strings.Cut(amount, ".")
	if err != nil || places > canonicaljson.MaxSafeInteger || uint64(len(fraction)) > places {
		return resultError(SchemaUnsupported)
	}
	return nil
}
