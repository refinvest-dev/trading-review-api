package importpins

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
)

func TestApprovalStrictDecoderAndExactComparison(t *testing.T) {
	for _, kind := range []string{"ok", "unknown", "case", "duplicate", "escaped-duplicate", "bom", "surrogate", "trailing", "float-version", "exponent-version", "null", "depth", "bytes", "count", "duplicate-profile", "duplicate-policy", "bad-pin", "changed-policy", "changed-pin-raw", "changed-terms", "changed-profile", "changed-report", "changed-build"} {
		t.Run(kind, func(t *testing.T) {
			f := newSupplyFixture(t)
			record := approvalFixture(f)
			binding := record["approvedBindings"].([]any)[0].(map[string]any)
			switch kind {
			case "unknown":
				record["approved"] = true
			case "case":
				record["SchemaVersion"] = 1
				delete(record, "schemaVersion")
			case "count":
				for len(record["approvedBindings"].([]any)) < 17 {
					record["approvedBindings"] = append(record["approvedBindings"].([]any), binding)
				}
			case "duplicate-profile", "duplicate-policy":
				second := supplyCopy(t, binding)
				if kind == "duplicate-policy" {
					second["profileID"] = "another-profile"
				}
				record["approvedBindings"] = append(record["approvedBindings"].([]any), second)
			case "bad-pin":
				binding["versionSetJSON"] = "{}"
			case "changed-policy":
				binding["policy"].(map[string]any)["retentionPolicy"] = "another-policy"
			case "changed-pin-raw":
				binding["versionSetJSON"] = " " + binding["versionSetJSON"].(string)
			case "changed-terms":
				binding["termsSnapshot"].(map[string]any)["sha256"] = strings.Repeat("f", 64)
			case "changed-profile":
				binding["profileID"] = "another-profile"
			case "changed-report":
				binding["supportReportSha256"] = strings.Repeat("f", 64)
			case "changed-build":
				record["buildBindings"].(map[string]any)["readerArtifactSha256"] = strings.Repeat("f", 64)
			}
			raw := supplyEncode(record)
			switch kind {
			case "duplicate":
				raw = bytes.Replace(raw, []byte(`"schemaVersion":1`), []byte(`"schemaVersion":1,"schemaVersion":1`), 1)
			case "escaped-duplicate":
				raw = bytes.Replace(raw, []byte(`"schemaVersion":1`), []byte(`"schemaVersion":1,"schema\u0056ersion":1`), 1)
			case "bom":
				raw = append([]byte{239, 187, 191}, raw...)
			case "surrogate":
				raw = bytes.Replace(raw, []byte(`"approvalID":"synthetic-approval-v1"`), []byte(`"approvalID":"\ud800"`), 1)
			case "trailing":
				raw = append(raw, []byte(` {}`)...)
			case "float-version":
				raw = bytes.Replace(raw, []byte(`"schemaVersion":1`), []byte(`"schemaVersion":1.0`), 1)
			case "exponent-version":
				raw = bytes.Replace(raw, []byte(`"schemaVersion":1`), []byte(`"schemaVersion":1e999999999`), 1)
			case "null":
				raw = []byte("null")
			case "depth":
				raw = []byte(`{"x":[[[[]]]]}`)
			case "bytes":
				raw = bytes.Repeat([]byte(" "), maxApprovalBytes+1)
			}
			schemas, err := compileSupplySchemas()
			if err != nil {
				t.Fatal(err)
			}
			v, err := decodeApproval(supplyContext(t), string(raw), schemas, f.anchor, f.builds)
			if err == nil {
				err = v.verify(context.Background(), f.approved)
			}
			if kind == "ok" {
				if err != nil || v.finish() != nil {
					t.Fatal("valid approval", err)
				}
			} else if err == nil {
				t.Fatal("invalid approval admitted")
			}
			if (kind == "bytes" || kind == "count" || kind == "depth") && !errors.Is(err, pinport.ErrBudget) {
				t.Fatal("budget category", err)
			}
		})
	}
}

func TestApprovalMustMatchWholeProfileSet(t *testing.T) {
	f := newSupplyFixture(t)
	record := approvalFixture(f)
	second := supplyCopy(t, record["approvedBindings"].([]any)[0].(map[string]any))
	second["profileID"] = "extra-profile"
	second["policy"].(map[string]any)["dataPolicyVersion"] = "EXTRA_POLICY"
	record["approvedBindings"] = append(record["approvedBindings"].([]any), second)
	schemas, err := compileSupplySchemas()
	if err != nil {
		t.Fatal(err)
	}
	v, err := decodeApproval(supplyContext(t), string(supplyEncode(record)), schemas, f.anchor, f.builds)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.verify(context.Background(), f.approved); err != nil {
		t.Fatal(err)
	}
	if v.finish() == nil {
		t.Fatal("unused approval accepted")
	}
	if v.verify(context.Background(), f.approved) == nil {
		t.Fatal("duplicate candidate accepted")
	}
	if v.verify(context.Background(), command.PinSupportBinding{}) == nil {
		t.Fatal("unknown profile accepted")
	}
}

func TestApprovalProfileCountBoundary(t *testing.T) {
	f := newSupplyFixture(t)
	record := approvalFixture(f)
	first := record["approvedBindings"].([]any)[0].(map[string]any)
	for i := 1; i < 16; i++ {
		entry := supplyCopy(t, first)
		entry["profileID"] = strings.Repeat("a", i)
		entry["policy"].(map[string]any)["dataPolicyVersion"] = strings.Repeat("B", i)
		record["approvedBindings"] = append(record["approvedBindings"].([]any), entry)
	}
	schemas, err := compileSupplySchemas()
	if err != nil {
		t.Fatal(err)
	}
	v, err := decodeApproval(supplyContext(t), string(supplyEncode(record)), schemas, f.anchor, f.builds)
	if err != nil || len(v.approved) != 16 {
		t.Fatal("exact 16 bindings rejected", err)
	}
	for _, candidate := range v.approved {
		if err := v.verify(context.Background(), candidate); err != nil {
			t.Fatal(err)
		}
	}
	if err := v.finish(); err != nil {
		t.Fatal(err)
	}
}

func FuzzApprovalRecordRejectsWithoutPanic(f *testing.F) {
	f.Add([]byte(`{}`))
	f.Add([]byte(`null`))
	f.Add([]byte(`{"schemaVersion":1}`))
	schemas, err := compileSupplySchemas()
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > maxApprovalBytes+1 {
			return
		}
		_, _ = decodeApproval(context.Background(), string(raw), schemas, strings.Repeat("a", 64), command.PinBuildBindings{})
	})
}
