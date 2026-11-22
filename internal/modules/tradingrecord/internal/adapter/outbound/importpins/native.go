package importpins

import (
	"errors"
	"fmt"
	"reflect"
	"unicode/utf8"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/importpins/pinidentity"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/importpins"
)

// BindNative checks one selected profile's owned inputs and ADR-085 identity.
// It performs no I/O and does not approve the entire manifest/schema, release,
// build/report, actual descriptor support or executable availability.
func BindNative(
	pins pinport.PinnedValues,
	origin pinport.NativeOrigin,
	archives pinport.ArchiveInputs,
) (pinport.PreparedSelection, error) {
	prepared, err := pinport.NewPreparedSelection(pins, origin, archives)
	if err != nil {
		return pinport.PreparedSelection{}, err
	}

	if _, err := pinidentity.Verify(pins.VersionsJSON()); err != nil {
		if errors.Is(err, pinidentity.ErrLimit) {
			return pinport.PreparedSelection{}, pinport.ErrBudget
		}
		return pinport.PreparedSelection{}, fmt.Errorf("%w: %w", pinport.ErrIdentity, err)
	}
	decoded, err := Decode(pins.Policy(), pins.VersionsJSON())
	if err != nil || !reflect.DeepEqual(decoded.Versions, pins.Versions()) {
		return pinport.PreparedSelection{}, pinport.ErrBinding
	}
	if !storedPolicyFits(pins.Policy()) {
		return pinport.PreparedSelection{}, pinport.ErrBinding
	}

	var manifest bindingManifest
	var evidence bindingEvidence
	var terms bindingTerms
	for _, input := range []struct {
		kind   string
		raw    string
		depth  int
		target any
	}{
		{"manifest", archives.Manifest.Raw(), 4, &manifest},
		{"evidence", archives.Evidence.Raw(), 2, &evidence},
		{"terms", archives.Terms.Raw(), 3, &terms},
	} {
		if err := decodeBinding(input.kind, input.raw, input.depth, input.target); err != nil {
			return pinport.PreparedSelection{}, err
		}
	}
	if err := selectedBinding(pins, origin, manifest, evidence, terms); err != nil {
		return pinport.PreparedSelection{}, err
	}
	return prepared, nil
}

func selectedBinding(pins pinport.PinnedValues, origin pinport.NativeOrigin,
	manifest bindingManifest, evidence bindingEvidence, terms bindingTerms,
) error {
	if len(manifest.Profiles) > 16 || len(manifest.Bindings) > 16 || len(terms.Instruments) > 128 {
		return pinport.ErrBudget
	}
	if manifest.Version != 1 || evidence.Version != 1 || terms.Version != 1 ||
		len(manifest.Profiles) == 0 || len(manifest.Bindings) == 0 {
		return pinport.ErrBinding
	}
	var selected *bindingProfile
	seen := map[string]bool{}
	for i := range manifest.Profiles {
		profile := &manifest.Profiles[i]
		if profile.ID == "" || seen[profile.ID] {
			return pinport.ErrBinding
		}
		seen[profile.ID] = true
		if profile.ID == origin.ProfileID {
			selected = profile
		}
	}
	if selected == nil || !seen[manifest.Default] ||
		manifest.Bindings[pins.Policy().DataPolicyVersion] != origin.ProfileID {
		return pinport.ErrBinding
	}
	for _, target := range manifest.Bindings {
		if !seen[target] {
			return pinport.ErrBinding
		}
	}
	policy := policyFields(pins.Policy())
	if !reflect.DeepEqual(selected.Policy, policy) || !reflect.DeepEqual(evidence.Policy, policy) ||
		selected.RawPin != pins.VersionsJSON() || evidence.RawPin != pins.VersionsJSON() ||
		selected.Evidence != origin.EvidenceSHA256 || evidence.Profile != origin.ProfileID ||
		evidence.Rule != origin.HashRule || evidence.Terms.ID != origin.TermsID ||
		evidence.Terms.SHA != origin.TermsSHA256 || terms.ID != origin.TermsID {
		return pinport.ErrBinding
	}

	if terms.Scope.Venue != "BINANCE" || terms.Scope.Product != "LINEAR_PERPETUAL" ||
		terms.Scope.Mode != "ONE_WAY" || len(terms.Instruments) == 0 {
		return pinport.ErrBinding
	}
	versions := make(map[string]string, len(terms.Instruments))
	for _, instrument := range terms.Instruments {
		if _, duplicate := versions[instrument.ID]; duplicate {
			return pinport.ErrBinding
		}
		versions[instrument.ID] = instrument.Version
	}
	if !reflect.DeepEqual(versions, pins.Versions().Reconstruction.InstrumentTermsVersionByInstrument) {
		return pinport.ErrBinding
	}
	return nil
}

func policyFields(policy importing.Policy) map[string]string {
	return map[string]string{
		"dataPolicyVersion":     policy.DataPolicyVersion,
		"retentionPolicy":       policy.RetentionPolicy,
		"maskingPolicyVersion":  policy.MaskingPolicyVersion,
		"evidenceRetention":     policy.EvidenceRetention,
		"deletionPolicyVersion": policy.DeletionPolicyVersion,
	}
}

func storedPolicyFits(policy importing.Policy) bool {
	for _, value := range policyFields(policy) {
		if utf8.RuneCountInString(value) > 100 {
			return false
		}
	}
	return true
}
