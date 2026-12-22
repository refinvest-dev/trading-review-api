package importpins

import (
	"reflect"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
)

type supplyTermIdentity struct{ instrument, version string }

var supplyDecimal = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]+)?$`)

func validateSupplyTerms(terms bindingTerms, all map[supplyTermIdentity]any) error {
	seen := map[string]bool{}
	for _, descriptor := range terms.Instruments {
		if seen[descriptor.ID] || !immutableSupplyText(descriptor.ID, 200, false) ||
			!immutableSupplyText(descriptor.Symbol, 200, false) || !immutableSupplyText(descriptor.Asset, 100, false) ||
			!immutableSupplyText(descriptor.Version, 200, true) {
			return pinport.ErrBinding
		}
		seen[descriptor.ID] = true
		for _, decimal := range []string{descriptor.Step, descriptor.Tick, descriptor.Multiplier} {
			if len(decimal) > 100 || !supplyDecimal.MatchString(decimal) || !strings.ContainsAny(decimal, "123456789") {
				return pinport.ErrBinding
			}
		}
		key := supplyTermIdentity{descriptor.ID, descriptor.Version}
		if previous, exists := all[key]; exists && !reflect.DeepEqual(previous, descriptor) {
			return pinport.ErrBinding
		}
		all[key] = descriptor
	}
	return nil
}

func immutableSupplyText(value string, limit int, version bool) bool {
	if value == "" || utf8.RuneCountInString(value) > limit || strings.TrimSpace(value) != value {
		return false
	}
	if version && (strings.EqualFold(value, "latest") || strings.EqualFold(value, "current")) {
		return false
	}
	return strings.IndexFunc(value, unicode.IsControl) < 0
}
