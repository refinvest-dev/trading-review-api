package importpins

import (
	"crypto/sha256"
	"encoding/hex"

	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
)

// DecodeStoredTerms verifies the terms snapshot a Session was created under against its origin digest and
// its stored pin, and returns the canonical `instruments` array a Run carries. The current configuration
// is never consulted, so a snapshot that has since been replaced still decodes.
func DecodeStoredTerms(pins pinport.PinnedValues, origin pinport.NativeOrigin, termsRaw string) (string, error) {
	if err := origin.Validate(); err != nil {
		return "", err
	}
	if len(termsRaw) > pinport.MaxTermsBytes {
		return "", pinport.ErrBudget
	}
	hash := sha256.Sum256([]byte(termsRaw))
	if termsRaw == "" || hex.EncodeToString(hash[:]) != origin.TermsSHA256 {
		return "", pinport.ErrBinding
	}

	var terms bindingTerms
	if err := decodeBinding("terms", termsRaw, 3, &terms); err != nil {
		return "", err
	}
	if err := selectedTermsBinding(pins, origin, terms); err != nil {
		return "", err
	}

	instruments, err := normalizationrun.CanonicalField(termsRaw, "instruments")
	if err != nil {
		return "", pinport.ErrBinding
	}
	return instruments, nil
}
