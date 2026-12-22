package importpins

import (
	"testing"

	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
)

func TestProviderSupportsOnlyTheExactStoredPin(t *testing.T) {
	f := newSupplyFixture(t)
	ctx := supplyContext(t)
	p, err := LoadProvider(ctx, f.inventory(), f.open, f.trust())
	if err != nil {
		t.Fatal(err)
	}
	selected, err := p.Resolve(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	policy := importing.Policy{
		DataPolicyVersion: selected.DataPolicyVersion, RetentionPolicy: selected.RetentionPolicy,
		MaskingPolicyVersion: selected.MaskingPolicyVersion, EvidenceRetention: selected.EvidenceRetention,
		DeletionPolicyVersion: selected.DeletionPolicyVersion,
	}
	origin := pinport.NativeOrigin{
		HashRule: selected.Origin.HashRule, ManifestSHA256: selected.Origin.ManifestSHA256, ProfileID: selected.Origin.ProfileID,
		EvidenceSHA256: selected.Origin.EvidenceSHA256, TermsID: selected.Origin.TermsID, TermsSHA256: selected.Origin.TermsSHA256,
	}

	if !p.Supports(origin, policy, selected.VersionSetJSON) {
		t.Fatal("the release does not support its own selection")
	}

	for name, change := range map[string]func(*pinport.NativeOrigin, *importing.Policy, *string){
		"profile":  func(o *pinport.NativeOrigin, _ *importing.Policy, _ *string) { o.ProfileID = "other" },
		"manifest": func(o *pinport.NativeOrigin, _ *importing.Policy, _ *string) { o.ManifestSHA256 = "0" },
		"terms":    func(o *pinport.NativeOrigin, _ *importing.Policy, _ *string) { o.TermsSHA256 = "0" },
		"policy":   func(_ *pinport.NativeOrigin, p *importing.Policy, _ *string) { p.RetentionPolicy += "x" },
		"pin":      func(_ *pinport.NativeOrigin, _ *importing.Policy, v *string) { *v += " " },
		"empty":    func(_ *pinport.NativeOrigin, _ *importing.Policy, v *string) { *v = "" },
	} {
		o, pl, v := origin, policy, selected.VersionSetJSON
		change(&o, &pl, &v)
		if p.Supports(o, pl, v) {
			t.Errorf("a different %s was reported as supported", name)
		}
	}

	var missing *Provider
	if missing.Supports(origin, policy, selected.VersionSetJSON) {
		t.Fatal("a nil provider supports nothing")
	}
}
