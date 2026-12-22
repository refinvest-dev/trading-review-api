package importpins

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
)

func TestProviderRejectsWholeBundleMismatchAndSelfApproval(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*supplyFixture)
	}{
		{"unknown-manifest", func(f *supplyFixture) { f.manifest["approved"] = true }},
		{"unknown-evidence", func(f *supplyFixture) { f.evidence["manifestSha256"] = strings.Repeat("0", 64) }},
		{"unknown-release", func(f *supplyFixture) { f.release["defaultProfileID"] = "x" }},
		{"unknown-descriptor", func(f *supplyFixture) { f.terms["instruments"].([]any)[0].(map[string]any)["venue"] = "BINANCE" }},
		{"wrong-default", func(f *supplyFixture) { f.manifest["defaultProfileID"] = "missing" }},
		{"dangling-policy", func(f *supplyFixture) { f.manifest["policyBindings"].(map[string]any)["OTHER"] = "missing" }},
		{"duplicate-profile", func(f *supplyFixture) { p := f.manifest["profiles"].([]any); f.manifest["profiles"] = append(p, p[0]) }},
		{"duplicate-release-profile", func(f *supplyFixture) { p := f.release["profiles"].([]any); f.release["profiles"] = append(p, p[0]) }},
		{"wrong-evidence-profile", func(f *supplyFixture) { f.evidence["profileID"] = "missing" }},
		{"wrong-evidence-policy", func(f *supplyFixture) { f.evidence["policy"].(map[string]any)["retentionPolicy"] = "OTHER" }},
		{"raw-pin-not-exact", func(f *supplyFixture) { f.evidence["versionSetJSON"] = f.evidence["versionSetJSON"].(string) + " " }},
		{"descriptor-version", func(f *supplyFixture) {
			f.terms["instruments"].([]any)[0].(map[string]any)["instrumentTermsVersion"] = "OTHER"
		}},
		{"duplicate-instrument", func(f *supplyFixture) { p := f.terms["instruments"].([]any); f.terms["instruments"] = append(p, p[0]) }},
		{"empty-catalog", func(f *supplyFixture) { f.terms["instruments"] = []any{} }},
		{"zero-decimal", func(f *supplyFixture) { f.terms["instruments"].([]any)[0].(map[string]any)["priceTick"] = "0.00" }},
		{"exponent-decimal", func(f *supplyFixture) { f.terms["instruments"].([]any)[0].(map[string]any)["priceTick"] = "1e-1" }},
		{"numeric-decimal", func(f *supplyFixture) { f.terms["instruments"].([]any)[0].(map[string]any)["priceTick"] = 0.1 }},
		{"current-version", func(f *supplyFixture) {
			f.terms["instruments"].([]any)[0].(map[string]any)["instrumentTermsVersion"] = "current"
		}},
		{"control-symbol", func(f *supplyFixture) { f.terms["instruments"].([]any)[0].(map[string]any)["venueSymbol"] = "a\x00b" }},
		{"hash-identity", func(f *supplyFixture) {
			p := f.manifest["profiles"].([]any)[0].(map[string]any)
			p["versionSetJSON"] = strings.ReplaceAll(p["versionSetJSON"].(string), "191d60cd24fba92e0dd319c98d67112c38d0b069c911d2d308bc6342c84df952", strings.Repeat("0", 64))
			f.evidence["versionSetJSON"] = p["versionSetJSON"]
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			f := newSupplyFixture(t)
			test.mutate(f)
			f.pack()
			p, err := LoadProvider(supplyContext(t), f.inventory(), f.open, f.trust())
			if err == nil || p != nil {
				t.Fatal("invalid bundle published")
			}
			if f.opens != f.closes {
				t.Fatal("invalid bundle leaked stream")
			}
		})
	}
	t.Run("same-version-changed-descriptor-needs-independent-report", func(t *testing.T) {
		f := newSupplyFixture(t)
		f.terms["instruments"].([]any)[0].(map[string]any)["priceTick"] = "999.00"
		f.pack() // all attacker-controlled digests are now coherent
		p, err := LoadProvider(supplyContext(t), f.inventory(), f.open, f.trust())
		if p != nil || err != ErrSupplyTrust || f.verified != 1 {
			t.Fatal("self-consistent replacement self-approved", err)
		}
	})
}

func addSupplyProfile(t *testing.T, f *supplyFixture, terms map[string]any, change func(map[string]any, map[string]any)) {
	t.Helper()
	n := len(f.manifest["profiles"].([]any)) + 1
	profile := supplyCopy(t, f.manifest["profiles"].([]any)[0].(map[string]any))
	evidence := supplyCopy(t, f.evidence)
	id, policy := fmt.Sprintf("profile-%d", n), fmt.Sprintf("POLICY_%d", n)
	profile["profileID"] = id
	profile["policy"].(map[string]any)["dataPolicyVersion"] = policy
	evidence["profileID"], evidence["evidenceID"], evidence["policy"] = id, fmt.Sprintf("evidence-%d", n), profile["policy"]
	if terms != nil {
		raw := supplyEncode(terms)
		// Whitespace is part of the exact archive digest and source budget.
		if pad, ok := terms["test-padding"].(int); ok {
			delete(terms, "test-padding")
			raw = supplyEncode(terms)
			raw = append(raw, bytes.Repeat([]byte(" "), pad-len(raw))...)
		}
		evidence["termsSnapshot"] = map[string]any{"snapshotID": terms["snapshotID"], "sha256": supplySHA(raw)}
		f.raw[supplySHA(raw)] = raw
	}
	if change != nil {
		change(profile, evidence)
	}
	eRaw := supplyEncode(evidence)
	eSHA := supplySHA(eRaw)
	profile["approvalEvidenceSha256"] = eSHA
	oldManifest := f.release["manifestSha256"].(string)
	delete(f.raw, oldManifest)
	delete(f.raw, f.anchor)
	f.manifest["profiles"] = append(f.manifest["profiles"].([]any), profile)
	f.manifest["policyBindings"].(map[string]any)[policy] = id
	mRaw := supplyEncode(f.manifest)
	mSHA := supplySHA(mRaw)
	f.release["manifestSha256"] = mSHA
	f.release["profiles"] = append(f.release["profiles"].([]any), map[string]any{"profileID": id, "approvalEvidenceSha256": eSHA, "termsSnapshot": evidence["termsSnapshot"]})
	rRaw := supplyEncode(f.release)
	f.anchor = supplySHA(rRaw)
	f.raw[eSHA], f.raw[mSHA], f.raw[f.anchor] = eRaw, mRaw, rRaw
}

func TestProviderChecksUnselectedProfilesAndSharesTerms(t *testing.T) {
	for _, count := range []int{16, 17} {
		t.Run(fmt.Sprintf("profile-boundary-%d", count), func(t *testing.T) {
			f := newSupplyFixture(t)
			for len(f.manifest["profiles"].([]any)) < count {
				addSupplyProfile(t, f, nil, nil)
			}
			trust := f.trust()
			trust.VerifySupport = func(context.Context, command.PinSupportBinding) error { f.verified++; return nil }
			p, err := LoadProvider(supplyContext(t), f.inventory(), f.open, trust)
			if count == 16 {
				if err != nil || p == nil || f.verified != 16 || f.opens != 19 {
					t.Fatal("exact profile boundary", err)
				}
			} else if p != nil || !errors.Is(err, pinport.ErrBudget) {
				t.Fatal("profile budget category", err)
			}
		})
	}
	t.Run("shared-terms-read-once-all-reports-checked", func(t *testing.T) {
		f := newSupplyFixture(t)
		addSupplyProfile(t, f, nil, nil)
		trust := f.trust()
		trust.VerifySupport = func(context.Context, command.PinSupportBinding) error { f.verified++; return nil } // synthetic verifier only
		p, err := LoadProvider(supplyContext(t), f.inventory(), f.open, trust)
		if err != nil || p == nil || f.opens != 5 || f.closes != 5 || f.verified != 2 {
			t.Fatal("shared bundle not fully checked", err)
		}
		policy := "POLICY_2"
		result, err := p.Resolve(context.Background(), &policy)
		if err != nil || result.DataPolicyVersion != policy {
			t.Fatal("exact policy selection failed", err)
		}
	})
	for _, kind := range []string{"bad-pin", "evidence-id-reused", "terms-id-reused", "descriptor-conflict"} {
		t.Run(kind, func(t *testing.T) {
			f := newSupplyFixture(t)
			var terms map[string]any
			if kind == "terms-id-reused" || kind == "descriptor-conflict" {
				terms = supplyCopy(t, f.terms)
				if kind == "descriptor-conflict" {
					terms["snapshotID"] = "another-snapshot"
				}
				terms["instruments"].([]any)[0].(map[string]any)["priceTick"] = "2.00"
			}
			addSupplyProfile(t, f, terms, func(p, e map[string]any) {
				if kind == "bad-pin" {
					p["versionSetJSON"] = "{}"
					e["versionSetJSON"] = "{}"
				}
				if kind == "evidence-id-reused" {
					e["evidenceID"] = f.evidence["evidenceID"]
				}
			})
			p, err := LoadProvider(supplyContext(t), f.inventory(), f.open, f.trust())
			if p != nil || err == nil || f.verified != 0 {
				t.Fatal("non-default profile escaped validation", err)
			}
		})
	}
}

func TestProviderBudgetDigestInventoryAndBoundedRead(t *testing.T) {
	for _, kind := range []string{"unreferenced", "missing", "duplicate", "count", "digest", "role-bytes", "aggregate-bytes"} {
		t.Run(kind, func(t *testing.T) {
			f := newSupplyFixture(t)
			if kind == "aggregate-bytes" {
				for i := 2; i <= 9; i++ {
					terms := supplyCopy(t, f.terms)
					terms["snapshotID"] = fmt.Sprintf("large-%d", i)
					terms["test-padding"] = pinport.MaxTermsBytes
					addSupplyProfile(t, f, terms, nil)
				}
			}
			inventory := f.inventory()
			switch kind {
			case "unreferenced":
				f.raw[strings.Repeat("f", 64)] = []byte("unused")
				inventory = f.inventory()
			case "missing":
				inventory = []string{f.anchor}
			case "duplicate":
				inventory = append(inventory, inventory[0])
			case "count":
				for len(inventory) <= maxSupplyArtifacts {
					inventory = append(inventory, inventory[0])
				}
			case "digest":
				f.raw[f.anchor] = append(f.raw[f.anchor], ' ')
			case "role-bytes":
				f.raw[f.anchor] = bytes.Repeat([]byte(" "), maxReleaseBytes+1)
			}
			p, err := LoadProvider(supplyContext(t), inventory, f.open, f.trust())
			if p != nil || err == nil {
				t.Fatal("invalid budget/digest/inventory accepted")
			}
			if kind == "role-bytes" || kind == "aggregate-bytes" || kind == "count" {
				if !errors.Is(err, pinport.ErrBudget) {
					t.Fatal("budget category lost", err)
				}
			}
			if f.opens != f.closes {
				t.Fatal("budget path leaked stream")
			}
		})
	}
	t.Run("read-stops-at-limit-plus-one", func(t *testing.T) {
		f := newSupplyFixture(t)
		read := 0
		closed := false
		open := func(context.Context, string) (io.ReadCloser, error) {
			return supplyReader{Reader: countingSupplyReader{&read}, close: func() error { closed = true; return nil }}, nil
		}
		if p, err := LoadProvider(supplyContext(t), f.inventory(), open, f.trust()); p != nil || !errors.Is(err, pinport.ErrBudget) || read != maxReleaseBytes+1 || !closed {
			t.Fatal("unbounded read", err, read)
		}
	})
}

type countingSupplyReader struct{ count *int }

func (r countingSupplyReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	*r.count += len(p)
	return len(p), nil
}
