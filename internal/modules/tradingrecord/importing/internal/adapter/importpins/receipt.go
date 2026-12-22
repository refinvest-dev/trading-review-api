package importpins

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/importpins/pinidentity"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
)

// DecodeNativeReceipt reads the original pin/metadata without current approval,
// actual terms bytes or an executable. An unknown rule is not guessed as legacy.
func DecodeNativeReceipt(
	policy importing.Policy,
	raw string,
	origin pinport.NativeOrigin,
	manifestRaw, evidenceRaw string,
) (pinport.PinnedValues, error) {
	if err := origin.Validate(); err != nil {
		return pinport.PinnedValues{}, err
	}
	for _, input := range []struct {
		raw, digest string
		limit       int
	}{
		{manifestRaw, origin.ManifestSHA256, pinport.MaxManifestBytes},
		{evidenceRaw, origin.EvidenceSHA256, pinport.MaxEvidenceBytes},
	} {
		if len(input.raw) > input.limit {
			return pinport.PinnedValues{}, pinport.ErrBudget
		}
		hash := sha256.Sum256([]byte(input.raw))
		if input.raw == "" || hex.EncodeToString(hash[:]) != input.digest {
			return pinport.PinnedValues{}, pinport.ErrBinding
		}
	}
	pins, err := nativePinnedValues(policy, raw)
	if err != nil {
		return pinport.PinnedValues{}, err
	}
	var manifest bindingManifest
	var evidence bindingEvidence
	if err := decodeBinding("manifest", manifestRaw, 4, &manifest); err != nil {
		return pinport.PinnedValues{}, err
	}
	if err := decodeBinding("evidence", evidenceRaw, 2, &evidence); err != nil {
		return pinport.PinnedValues{}, err
	}
	if err := selectedMetadataBinding(pins, origin, manifest, evidence); err != nil {
		return pinport.PinnedValues{}, err
	}
	return pins, nil
}

func nativePinnedValues(policy importing.Policy, raw string) (pinport.PinnedValues, error) {
	if _, err := pinidentity.Verify(raw); err != nil {
		if errors.Is(err, pinidentity.ErrLimit) {
			return pinport.PinnedValues{}, pinport.ErrBudget
		}
		return pinport.PinnedValues{}, fmt.Errorf("%w: %w", pinport.ErrIdentity, err)
	}
	decoded, err := Decode(policy, raw)
	if err != nil || !storedPolicyFits(policy) {
		return pinport.PinnedValues{}, pinport.ErrBinding
	}
	return pinport.NewPinnedValues(decoded)
}
