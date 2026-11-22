package importpins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
)

type supplyFixture struct {
	manifest, evidence, terms, release map[string]any
	raw                                map[string][]byte
	anchor                             string
	builds                             command.PinBuildBindings
	approved                           command.PinSupportBinding
	opens, closes, verified            int
}

func supplyDocument(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func supplyEncode(value any) []byte {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return raw
}

func supplyCopy(t *testing.T, source map[string]any) map[string]any {
	return supplyDocument(t, supplyEncode(source))
}

func newSupplyFixture(t *testing.T) *supplyFixture {
	t.Helper()
	read := func(kind string) map[string]any {
		raw, err := os.ReadFile("../../../../../../../scripts/testdata/import-pin-supply/" + kind + ".json")
		if err != nil {
			t.Fatal(err)
		}
		return supplyDocument(t, raw)
	}
	f := &supplyFixture{manifest: read("manifest"), evidence: read("evidence"), terms: read("terms"), release: read("release")}
	b := f.evidence["buildBindings"].(map[string]any)
	f.builds = command.PinBuildBindings{ProducerSHA256: b["producerArtifactSha256"].(string), ReaderSHA256: b["readerArtifactSha256"].(string), ComputeSHA256: b["computeArtifactSha256"].(string)}
	f.pack()
	p := f.evidence["policy"].(map[string]any)
	ref := f.evidence["termsSnapshot"].(map[string]any)
	f.approved = command.PinSupportBinding{ProfileID: f.evidence["profileID"].(string), DataPolicyVersion: p["dataPolicyVersion"].(string),
		RetentionPolicy: p["retentionPolicy"].(string), MaskingPolicyVersion: p["maskingPolicyVersion"].(string),
		EvidenceRetention: p["evidenceRetention"].(string), DeletionPolicyVersion: p["deletionPolicyVersion"].(string),
		VersionSetJSON: f.evidence["versionSetJSON"].(string), TermsID: ref["snapshotID"].(string), TermsSHA256: ref["sha256"].(string),
		Builds: f.builds, ReportSHA256: f.evidence["supportReportSha256"].(string)}
	return f
}

func (f *supplyFixture) pack() {
	terms := supplyEncode(f.terms)
	ref := map[string]any{"snapshotID": f.terms["snapshotID"], "sha256": supplySHA(terms)}
	f.evidence["termsSnapshot"] = ref
	evidence := supplyEncode(f.evidence)
	for _, item := range f.manifest["profiles"].([]any) {
		profile := item.(map[string]any)
		if profile["profileID"] == f.evidence["profileID"] {
			profile["approvalEvidenceSha256"] = supplySHA(evidence)
		}
	}
	manifest := supplyEncode(f.manifest)
	f.release["manifestSha256"] = supplySHA(manifest)
	for _, item := range f.release["profiles"].([]any) {
		profile := item.(map[string]any)
		if profile["profileID"] == f.evidence["profileID"] {
			profile["approvalEvidenceSha256"] = supplySHA(evidence)
			profile["termsSnapshot"] = ref
		}
	}
	release := supplyEncode(f.release)
	f.anchor = supplySHA(release)
	f.raw = map[string][]byte{f.anchor: release, supplySHA(manifest): manifest, supplySHA(evidence): evidence, supplySHA(terms): terms}
}

func (f *supplyFixture) inventory() []string {
	var result []string
	for key := range f.raw {
		result = append(result, key)
	}
	return result
}

type supplyReader struct {
	io.Reader
	close func() error
}

func (r supplyReader) Close() error { return r.close() }

func (f *supplyFixture) open(ctx context.Context, digest string) (io.ReadCloser, error) {
	f.opens++
	return supplyReader{Reader: bytes.NewReader(f.raw[digest]), close: func() error { f.closes++; return nil }}, nil
}

func (f *supplyFixture) trust() SupplyTrust {
	return SupplyTrust{ReleaseSHA256: f.anchor, Builds: f.builds, VerifySupport: func(ctx context.Context, got command.PinSupportBinding) error {
		f.verified++
		if got != f.approved {
			return errors.New("private report mismatch")
		}
		return nil
	}}
}

func supplyContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestProviderFixedSchemaDataMatchesCanonicalSources(t *testing.T) {
	for name, generated := range supplySchemaDocuments {
		raw, err := os.ReadFile("../../../../../../../docs/design/" + name)
		if err != nil {
			t.Fatal(err)
		}
		canonical := bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
		if string(canonical) != generated {
			t.Fatalf("generated schema drift: %s", name)
		}
	}
	if len(supplySchemaDocuments) != 4 {
		t.Fatal("missing schema")
	}
	if _, err := (denySupplySchemaLoader{}).Load("https://invalid.test/schema"); err != ErrSupplySchema {
		t.Fatal("external loader allowed")
	}
}

func TestProviderImmutableSelectionPreservesOriginalBytesWithoutFurtherIO(t *testing.T) {
	f := newSupplyFixture(t)
	ctx := supplyContext(t)
	inventory := f.inventory()
	p, err := LoadProvider(ctx, inventory, f.open, f.trust())
	if err != nil {
		t.Fatal(err)
	}
	if f.opens != 4 || f.closes != 4 || f.verified != 1 {
		t.Fatalf("lifecycle %d/%d/%d", f.opens, f.closes, f.verified)
	}
	result, err := p.Resolve(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.VersionSetJSON != f.approved.VersionSetJSON || result.TermsSnapshotJSON != string(supplyEncode(f.terms)) || result.Origin.TermsSHA256 != f.approved.TermsSHA256 {
		t.Fatal("original bytes/projection changed")
	}
	for i := range inventory {
		inventory[i] = "changed"
	}
	for digest := range f.raw {
		f.raw[digest] = []byte("changed")
	}
	result.Origin.TermsSHA256 = "changed"
	result.VersionSetJSON = "changed"
	policy := "TRADING_DATA_POLICY_V1"
	again, err := p.Resolve(ctx, &policy)
	if err != nil || again.VersionSetJSON != f.approved.VersionSetJSON || again.Origin.TermsSHA256 != f.approved.TermsSHA256 || f.opens != 4 {
		t.Fatal("snapshot aliased caller or reopened supply", err)
	}

	var workers sync.WaitGroup
	for i := 0; i < 8; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for j := 0; j < 20; j++ {
				r, err := p.Resolve(ctx, nil)
				if err != nil || r.VersionSetJSON != again.VersionSetJSON {
					t.Error("concurrent selection changed")
				}
				r.Origin.ProfileID = "local"
			}
		}()
	}
	workers.Wait()
	unknown := "UNKNOWN"
	if result, err := p.Resolve(ctx, &unknown); err != command.ErrVersionUnavailable || !reflect.DeepEqual(result, command.PinProfile{}) {
		t.Fatal("unknown policy fallback", err)
	}
}

func TestProviderTrustAndIOFailuresReturnNoProvider(t *testing.T) {
	for _, stage := range []string{"no-deadline", "nil-verifier", "wrong-anchor", "wrong-build", "report", "open", "read", "close", "cancel-read", "cancel-report"} {
		t.Run(stage, func(t *testing.T) {
			f := newSupplyFixture(t)
			ctx, cancel := context.WithCancel(supplyContext(t))
			defer cancel()
			trust := f.trust()
			open := OpenSupplyArtifact(f.open)
			switch stage {
			case "no-deadline":
				ctx = context.Background()
			case "nil-verifier":
				trust.VerifySupport = nil
			case "wrong-anchor":
				trust.ReleaseSHA256 = "bad"
			case "wrong-build":
				trust.Builds.ComputeSHA256 = f.anchor
			case "report":
				trust.VerifySupport = func(context.Context, command.PinSupportBinding) error { return errors.New("secret report body") }
			case "open":
				open = func(ctx context.Context, d string) (io.ReadCloser, error) {
					r, _ := f.open(ctx, d)
					return r, errors.New("private path")
				}
			case "read":
				open = func(ctx context.Context, d string) (io.ReadCloser, error) {
					f.opens++
					return supplyReader{Reader: brokenSupplyReader{}, close: func() error { f.closes++; return nil }}, nil
				}
			case "close":
				open = func(ctx context.Context, d string) (io.ReadCloser, error) {
					f.opens++
					return supplyReader{Reader: bytes.NewReader(f.raw[d]), close: func() error { f.closes++; return errors.New("private close") }}, nil
				}
			case "cancel-read":
				open = func(ctx context.Context, d string) (io.ReadCloser, error) {
					r, _ := f.open(ctx, d)
					cancel()
					return r, nil
				}
			case "cancel-report":
				trust.VerifySupport = func(context.Context, command.PinSupportBinding) error { cancel(); return nil }
			}
			p, err := LoadProvider(ctx, f.inventory(), open, trust)
			if p != nil || err == nil {
				t.Fatal("partial provider escaped")
			}
			if f.opens != f.closes {
				t.Fatalf("reader leak %d/%d", f.opens, f.closes)
			}
			if stage == "cancel-read" || stage == "cancel-report" {
				if !errors.Is(err, context.Canceled) {
					t.Fatal("cancel hidden", err)
				}
			}
		})
	}
}

type brokenSupplyReader struct{}

func (brokenSupplyReader) Read([]byte) (int, error) { return 0, errors.New("private read") }
