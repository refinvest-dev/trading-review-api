package compute

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/domain"
)

// testdata/result-integrity-v1.json is Compute's synthetic ADR-066 oracle, copied unchanged.
type vector struct {
	Payload        json.RawMessage `json:"terminalPayload"`
	SectionVectors map[string]struct {
		Canonical string `json:"canonicalJson"`
		SHA256    string `json:"expectedSha256"`
	} `json:"sectionVectors"`
}

func loadVector(t *testing.T) vector {
	t.Helper()
	raw, err := os.ReadFile("testdata/result-integrity-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vector
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

type memoryStage map[string][]domain.StagedItem

func (s memoryStage) Visit(section string, accept func(domain.StagedItem) error) error {
	rows := slices.Clone(s[section])
	slices.SortFunc(rows, func(a, b domain.StagedItem) int {
		return strings.Compare(domain.SortKey(a.Identity), domain.SortKey(b.Identity))
	})
	for _, row := range rows {
		if err := accept(row); err != nil {
			return err
		}
	}
	return nil
}

func (s memoryStage) Counts() (map[string]int64, error) {
	counts := map[string]int64{}
	for section, rows := range s {
		counts[section] = int64(len(rows))
	}
	for _, row := range s[domain.ReviewUnits] {
		var unit struct {
			Allocations      []any `json:"allocations"`
			ExclusionReasons []any `json:"exclusionReasons"`
		}
		if err := json.Unmarshal([]byte(row.JSON), &unit); err != nil {
			return nil, err
		}
		counts[domain.PositionAllocations] += int64(len(unit.Allocations))
		if len(unit.ExclusionReasons) != 0 {
			counts[domain.ExcludedReviewUnits]++
		}
	}
	return counts, nil
}

func expectation(t *testing.T, payload []byte) domain.ResultExpectation {
	t.Helper()
	var document struct {
		Job, Logical, Run, Session, Token, Input, Specification string
		Generation                                              int64
		Target                                                  map[string]any
		Manifest                                                struct {
			Hashes map[string]string `json:"sourceArtifactHashesByRole"`
		}
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(payload, &fields); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]any{
		"jobId": &document.Job, "coreLogicalJobId": &document.Logical, "coreNormalizationRunId": &document.Run,
		"coreImportSessionId": &document.Session, "attemptToken": &document.Token, "inputSetHash": &document.Input,
		"hashSpecificationVersion": &document.Specification, "deletionGeneration": &document.Generation,
		"targetVersionSet": &document.Target, "reconciliationManifest": &document.Manifest,
	} {
		if err := json.Unmarshal(fields[name], target); err != nil {
			t.Fatal(name, err)
		}
	}
	identity, err := json.Marshal(map[string]any{"hashSpecificationVersion": document.Specification,
		"targetVersionSet": document.Target})
	if err != nil {
		t.Fatal(err)
	}
	versions, err := normalizationrun.ReadVersionSet(string(identity))
	if err != nil {
		t.Fatal(err)
	}
	expected := domain.ResultExpectation{
		RunID: document.Run, JobID: document.Job, LogicalJobID: document.Logical, SessionID: document.Session,
		AttemptToken: document.Token, Generation: document.Generation, InputFingerprint: document.Input,
		Versions: versions, Pin: normalizationrun.ResultPinV1,
	}
	for role, sha := range document.Manifest.Hashes {
		expected.Artifacts = append(expected.Artifacts, normalizationrun.ArtifactInput{Role: role, SHA256: sha})
	}
	return expected
}

// verify reads a payload the way the receiver does and recomputes it from the staged rows.
func verify(t *testing.T, payload []byte, pinned []byte) (memoryStage, domain.VerifiedResult, error) {
	t.Helper()
	stage := memoryStage{}
	base, err := ReadResult(bytes.NewReader(payload), normalizationrun.ResultPinV1, func(section string, value any) error {
		item, err := domain.NewStagedItem(section, value)
		if err != nil {
			return err
		}
		stage[section] = append(stage[section], item)
		return nil
	})
	if err != nil {
		return nil, domain.VerifiedResult{}, err
	}
	// The stored base goes through JSON before it is verified.
	stored, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := domain.DecodeStored(string(stored))
	if err != nil {
		t.Fatal(err)
	}
	result, err := domain.VerifyStaged(decoded.(map[string]any), stage, expectation(t, pinned))
	return stage, result, err
}

func TestTheComputeOracleVerifiesFromItsStagedRows(t *testing.T) {
	v := loadVector(t)
	stage, result, err := verify(t, v.Payload, v.Payload)
	if err != nil {
		t.Fatal(err)
	}
	const oracle = "cfb13b971bfa0952d5c5a251daef94d7e76271960905ea5a6d516adc32ad4107"
	if result.ResultHash != oracle {
		t.Fatal(result.ResultHash)
	}
	for _, digest := range result.SectionDigests {
		item := digest.(map[string]any)
		section := item["sectionType"].(string)
		if item["sectionHash"] != v.SectionVectors[section].SHA256 {
			t.Error("section hash differs", section)
		}
	}
	if len(stage[domain.CanonicalRecords]) == 0 || len(stage[domain.ReconciliationManifest]) != 1 {
		t.Fatal("unexpected stage")
	}
}

// Any single changed, dropped or added value is refused with a safe code.
func TestAlteredPayloadsAreRefused(t *testing.T) {
	v := loadVector(t)
	var compact bytes.Buffer
	if err := json.Compact(&compact, v.Payload); err != nil {
		t.Fatal(err)
	}
	original := compact.String()
	alter := func(edit func(map[string]any)) string {
		var document map[string]any
		decoder := json.NewDecoder(strings.NewReader(original))
		decoder.UseNumber()
		if err := decoder.Decode(&document); err != nil {
			t.Fatal(err)
		}
		edit(document)
		raw, err := json.Marshal(document)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	first := func(document map[string]any, name string) map[string]any {
		return document[name].([]any)[0].(map[string]any)
	}

	cases := map[string]struct {
		payload string
		want    []string
	}{
		"record value": {alter(func(d map[string]any) { first(d, "canonicalRecords")["instrumentId"] = "other" }),
			[]string{domain.SectionHashMismatch, domain.EvidenceInvalid}},
		"dropped record": {alter(func(d map[string]any) { d["canonicalRecords"] = []any{} }),
			[]string{domain.CountMismatch}},
		"duplicate item": {alter(func(d map[string]any) {
			d["canonicalRecords"] = append(d["canonicalRecords"].([]any), first(d, "canonicalRecords"))
		}), []string{domain.CountMismatch}},
		"result hash": {alter(func(d map[string]any) { d["resultHash"] = strings.Repeat("0", 64) }),
			[]string{domain.ResultHashMismatch}},
		"manifest": {alter(func(d map[string]any) {
			d["reconciliationManifest"].(map[string]any)["cashFlowConservationPassed"] = false
		}), []string{domain.ManifestHashMismatch}},
		"unknown field": {alter(func(d map[string]any) { d["extra"] = "x" }), []string{domain.SchemaUnsupported}},
		"missing field": {alter(func(d map[string]any) { delete(d, "terminalAt") }), []string{domain.SchemaUnsupported}},
		"another run":   {alter(func(d map[string]any) { d["coreNormalizationRunId"] = "other" }), nil},
		"float count": {strings.Replace(original, `"deletionGeneration":1`, `"deletionGeneration":1.0`, 1),
			[]string{domain.InputHashMismatch}},
		"duplicate key": {strings.Replace(original, `{"jobId":`, `{"status":"COMPLETED","jobId":`, 1),
			[]string{domain.PayloadParseFailed}},
		"trailing value": {original + "{}", []string{domain.PayloadParseFailed}},
		"truncated":      {original[:len(original)/2], []string{domain.PayloadParseFailed}},
		"byte order":     {"\ufeff" + original, []string{domain.PayloadParseFailed}},
		"invalid utf8":   {strings.Replace(original, `"COMPLETED"`, "\"\xff\"", 1), []string{domain.PayloadParseFailed}},
		"nul character": {strings.Replace(original, `"COMPLETED"`, "\"\\u0000\"", 1),
			[]string{domain.SchemaUnsupported}},
	}
	for name, tc := range cases {
		_, _, err := verify(t, []byte(tc.payload), v.Payload)
		code, safe := domain.ResultCode(err)
		if tc.payload == original {
			t.Errorf("%s: the payload was not altered", name)
		}
		if !safe || tc.want != nil && !slices.Contains(tc.want, code) {
			t.Errorf("%s: %q %v", name, code, err)
		}
	}
}

func TestReadResultBoundsDepthAndItemSize(t *testing.T) {
	for name, payload := range map[string]string{
		"deep": `{"createdAt":` + strings.Repeat("[", 80) + strings.Repeat("]", 80) + `}`,
		"long": `{"createdAt":"` + strings.Repeat("a", maxString+1) + `"}`,
		"wide": `{"createdAt":[` + strings.Repeat(`"`+strings.Repeat("a", 1000)+`",`, maxItemBytes/1000+1) + `0]}`,
	} {
		_, err := ReadResult(strings.NewReader(payload), normalizationrun.ResultPinV1, func(string, any) error { return nil })
		if code, _ := domain.ResultCode(err); code != domain.TemporaryFailure {
			t.Error(name, code, err)
		}
	}

	failure := strconv.ErrRange
	_, err := ReadResult(strings.NewReader(`{"capability":["A"]}`), normalizationrun.ResultPinV1, func(string, any) error { return failure })
	if err != failure {
		t.Fatal("a staging failure was relabelled", err)
	}
}

// Only a supplement row has the larger bound. A row that names the records of every allocation of its unit
// outgrows the unit itself.
func TestReadResultBoundsASupplementRowApartFromOtherItems(t *testing.T) {
	// item is an object whose size, as the reader counts it, is every name and string plus one.
	item := func(size int) string {
		var out strings.Builder
		out.WriteString(`{"reviewUnitId":"a","pad":[`)
		for size -= len("reviewUnitId") + len("a") + len("pad") + 3; size > 0; {
			part := min(size-1, maxString/2)
			out.WriteString(`"` + strings.Repeat("a", part) + `",`)
			size -= part + 1
		}
		return strings.TrimSuffix(out.String(), ",") + `]}`
	}
	for name, tc := range map[string]struct {
		payload string
		limit   int
	}{
		"supplement row":    {`{"analyticsInputSupplement":{"reviewUnitEngineInputs":[%s]}}`, 8 << 20},
		"supplement schema": {`{"analyticsInputSupplement":{"schemaVersion":%s}}`, 4 << 20},
		"review unit":       {`{"reconciliationManifest":{"reviewUnits":[%s]}}`, 4 << 20},
		"canonical record":  {`{"canonicalRecords":[%s]}`, 4 << 20},
	} {
		for size, want := range map[int]string{tc.limit: "", tc.limit + 1: domain.TemporaryFailure} {
			payload := fmt.Sprintf(tc.payload, item(size))
			_, err := ReadResult(strings.NewReader(payload), normalizationrun.ResultPinV2, func(string, any) error { return nil })
			if code, _ := domain.ResultCode(err); code != want || want == "" && err != nil {
				t.Errorf("%s of %d: %v; want %q", name, size, err, want)
			}
		}
	}
}

// The supplement is staged only for a V2 Run. Under V1 it is read past and its presence stays in the base.
func TestReadResultStagesTheSupplementOfAV2RunOnly(t *testing.T) {
	const payload = `{"analyticsInputSupplement":{"schemaVersion":"S","reviewUnitEngineInputs":[{"reviewUnitId":"a"},` +
		`{"reviewUnitId":"b"}]},"terminalAt":"x"}`
	for pin, want := range map[normalizationrun.ResultPin][]string{
		normalizationrun.ResultPinV1: nil,
		normalizationrun.ResultPinV2: {domain.AnalyticsInputSupplementRows, domain.AnalyticsInputSupplementRows,
			normalizationrun.AnalyticsInputSupplement},
	} {
		var staged []string
		base, err := ReadResult(strings.NewReader(payload), pin, func(section string, _ any) error {
			staged = append(staged, section)
			return nil
		})
		if err != nil || !slices.Equal(staged, want) || base["analyticsInputSupplement"] == nil ||
			base["terminalAt"] != "x" {
			t.Fatal(pin, staged, base, err)
		}
	}
}

func TestReadResultJudgesTheSupplementRowsAsReceived(t *testing.T) {
	rows := func(value string) string {
		return `{"analyticsInputSupplement":{"reviewUnitEngineInputs":` + value + `}}`
	}
	for payload, want := range map[string]string{
		`{"analyticsInputSupplement":null}`: domain.SchemaUnsupported,
		rows(`{}`):                          domain.SchemaUnsupported,
		rows(`[null]`):                      domain.SchemaUnsupported,
		rows(`[{"reviewUnitId":"b"},{"reviewUnitId":"a"}]`): domain.SchemaUnsupported,
		rows(`[{"reviewUnitId":"a"},{"reviewUnitId":"a"}]`): domain.ItemConflict,
		// U+E000 sorts after a surrogate pair in UTF-16, unlike in bytes.
		rows(`[{"reviewUnitId":"\ue000"},{"reviewUnitId":"\ud83d\ude00"}]`): domain.SchemaUnsupported,
		rows(`[{"reviewUnitId":"a"`):                                        domain.PayloadParseFailed,
		`{"analyticsInputSupplement":`:                                      domain.PayloadParseFailed,
	} {
		_, err := ReadResult(strings.NewReader(payload), normalizationrun.ResultPinV2, func(string, any) error { return nil })
		if code, safe := domain.ResultCode(err); !safe || code != want {
			t.Errorf("%s: %v; want %s", payload, err, want)
		}
	}
}
