package domain

import (
	"encoding/json"
	"errors"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"os"
	"slices"
	"strings"
	"testing"
)

// testdata/result-integrity-v2.json is Context's synthetic ADR-070 oracle, copied unchanged.
type oracleV2 struct {
	Payload  json.RawMessage         `json:"terminalPayload"`
	Sections map[string]hashedVector `json:"sectionVectors"`
	Manifest hashedVector            `json:"manifestVector"`
	Result   hashedVector            `json:"resultDigestManifestVector"`
	Invalid  []struct {
		ID       string `json:"id"`
		Code     string `json:"expectedCode"`
		Mutation struct {
			Path        string `json:"path"`
			Value       any    `json:"value"`
			RemoveIndex *int   `json:"removeIndex"`
		} `json:"mutation"`
	} `json:"invalidCases"`
}

type hashedVector struct {
	SHA256 string `json:"expectedSha256"`
}

func loadOracleV2(t *testing.T) oracleV2 {
	t.Helper()
	raw, err := os.ReadFile("testdata/result-integrity-v2.json")
	if err != nil {
		t.Fatal(err)
	}
	var v oracleV2
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func (v oracleV2) document(t *testing.T) map[string]any {
	t.Helper()
	decoded, err := DecodeStored(string(v.Payload))
	if err != nil {
		t.Fatal(err)
	}
	return decoded.(map[string]any)
}

// rowStage holds staged rows in memory and records whether the reference checks were reached.
type rowStage struct {
	rows       map[string][]StagedItem
	references *int
}

func (s rowStage) Counts() (map[string]int64, error) {
	counts := map[string]int64{}
	for section, rows := range s.rows {
		counts[section] = int64(len(rows))
	}
	for _, row := range s.rows[ReviewUnits] {
		var unit struct {
			Allocations      []any `json:"allocations"`
			ExclusionReasons []any `json:"exclusionReasons"`
		}
		if err := json.Unmarshal([]byte(row.JSON), &unit); err != nil {
			return nil, err
		}
		counts[PositionAllocations] += int64(len(unit.Allocations))
		if len(unit.ExclusionReasons) != 0 {
			counts[ExcludedReviewUnits]++
		}
	}
	return counts, nil
}

func (s rowStage) Visit(section string, accept func(StagedItem) error) error {
	rows := slices.Clone(s.rows[section])
	slices.SortFunc(rows, func(a, b StagedItem) int { return strings.Compare(SortKey(a.Identity), SortKey(b.Identity)) })
	for _, row := range rows {
		if err := accept(row); err != nil {
			return err
		}
	}
	return nil
}

func (s rowStage) CheckSupplementReferences() error {
	*s.references++
	return nil
}

// stageDocument splits a document into the base and the rows the way the receiver stages them.
func stageDocument(t *testing.T, document map[string]any) (map[string]any, rowStage, error) {
	t.Helper()
	stage := rowStage{rows: map[string][]StagedItem{}, references: new(int)}
	var failure error
	add := func(section string, value any) {
		item, err := NewStagedItem(section, value)
		if err != nil {
			failure = errors.Join(failure, err)
			return
		}
		stage.rows[section] = append(stage.rows[section], item)
	}
	// move stages the members of an array and leaves the empty array the base document keeps.
	move := func(owner map[string]any, name, section string) {
		items, ok := owner[name].([]any)
		if !ok {
			return
		}
		for _, item := range items {
			add(section, item)
		}
		owner[name] = []any{}
	}
	move(document, "artifactCoverages", ArtifactCoverages)
	move(document, "canonicalRecords", CanonicalRecords)
	move(document, "sourceEvidenceSnapshots", SourceEvidenceSnapshots)
	move(document, "capability", Capabilities)
	manifest := document["reconciliationManifest"].(map[string]any)
	move(manifest, "reviewUnits", ReviewUnits)
	move(manifest, "reconciliationMatches", ReconciliationMatches)
	move(manifest, "reconciliationIssues", ReconciliationIssues)
	add(ReconciliationManifest, manifest)
	quality := document["qualityReport"].(map[string]any)
	move(quality, "validationIssues", ValidationIssues)
	add(QualityReport, quality)
	document["qualityReport"] = map[string]any{}
	if supplement, ok := document[SupplementRootField].(map[string]any); ok {
		move(supplement, SupplementRowsField, AnalyticsInputSupplementRows)
		add(normalizationrun.AnalyticsInputSupplement, supplement)
		document[SupplementRootField] = map[string]any{}
	}
	document[StageFormatField] = StageFormat
	return document, stage, failure
}

func expectationOf(t *testing.T, document map[string]any, pin normalizationrun.ResultPin) ResultExpectation {
	t.Helper()
	text := func(name string) string { value, _ := document[name].(string); return value }
	identity, err := json.Marshal(map[string]any{"hashSpecificationVersion": document["hashSpecificationVersion"],
		"targetVersionSet": document["targetVersionSet"]})
	if err != nil {
		t.Fatal(err)
	}
	versions, err := normalizationrun.ReadVersionSet(string(identity))
	if err != nil {
		t.Fatal(err)
	}
	generation, err := document["deletionGeneration"].(json.Number).Int64()
	if err != nil {
		t.Fatal(err)
	}
	expected := ResultExpectation{RunID: text("coreNormalizationRunId"), JobID: text("jobId"),
		LogicalJobID: text("coreLogicalJobId"), SessionID: text("coreImportSessionId"),
		AttemptToken: text("attemptToken"), InputFingerprint: text("inputSetHash"), Generation: generation,
		Versions: versions, Pin: pin}
	manifest := document["reconciliationManifest"].(map[string]any)
	for role, sha := range manifest["sourceArtifactHashesByRole"].(map[string]any) {
		expected.Artifacts = append(expected.Artifacts, normalizationrun.ArtifactInput{Role: role, SHA256: sha.(string)})
	}
	return expected
}

// verifyDocument stages a document and verifies it against a Run pinned to pin.
func verifyDocument(t *testing.T, document map[string]any, pin normalizationrun.ResultPin) (rowStage, VerifiedResult, error) {
	t.Helper()
	expected := expectationOf(t, document, pin)
	base, stage, err := stageDocument(t, document)
	if err != nil {
		return stage, VerifiedResult{}, err
	}
	result, err := VerifyStaged(base, stage, expected)
	return stage, result, err
}

func wantCode(t *testing.T, name string, err error, want string) {
	t.Helper()
	code, safe := ResultCode(err)
	if want == "" && err == nil {
		return
	}
	if !safe || code != want {
		t.Errorf("%s: %v; want %q", name, err, want)
	}
}

func TestTheContextV2OracleVerifiesFromStagedRows(t *testing.T) {
	v := loadOracleV2(t)
	stage, result, err := verifyDocument(t, v.document(t), normalizationrun.ResultPinV2)
	if err != nil {
		t.Fatal(err)
	}
	if result.ResultHash != v.Result.SHA256 || result.ManifestHash != v.Manifest.SHA256 ||
		result.LedgerContentHash != v.Sections[CanonicalRecords].SHA256 {
		t.Fatalf("result %s, manifest %s", result.ResultHash, result.ManifestHash)
	}
	if len(result.SectionDigests) != len(v.Sections) {
		t.Fatal("section count", len(result.SectionDigests))
	}
	for _, digest := range result.SectionDigests {
		item := digest.(map[string]any)
		section := item["sectionType"].(string)
		if item["sectionHash"] != v.Sections[section].SHA256 ||
			item["hashSpecificationVersion"] != normalizationrun.ResultPinV2.HashSpecificationVersion {
			t.Error("section digest differs", section)
		}
	}
	if *stage.references != 1 {
		t.Fatal("reference checks ran", *stage.references)
	}
}

// The invalid cases change a value without recomputing hashes. Three break a rule of one row, one of them by
// the records that it leaves without an allocation; the other two compare rows of different sections and are left to
// the reference checks of the stage.
func TestTheContextInvalidCases(t *testing.T) {
	v := loadOracleV2(t)
	rowLocal := map[string]bool{"UNKNOWN_ALLOCATION_EVIDENCE_RECORD": true, "MISSING_ALLOCATION_ROW": true,
		"NULL_REAL_ZERO_FEE": true}
	for _, invalid := range v.Invalid {
		document := v.document(t)
		path := strings.Split(strings.TrimPrefix(invalid.Mutation.Path, "/terminalPayload/"), "/")
		mutate(t, document, path, invalid.Mutation.Value, invalid.Mutation.RemoveIndex)
		stage, _, err := verifyDocument(t, document, normalizationrun.ResultPinV2)
		if rowLocal[invalid.ID] {
			wantCode(t, invalid.ID, err, invalid.Code)
		} else if *stage.references != 1 {
			t.Errorf("%s did not reach the reference checks: %v", invalid.ID, err)
		}
	}
	if len(v.Invalid) != 5 {
		t.Fatal("unexpected invalid cases", len(v.Invalid))
	}
}

func mutate(t *testing.T, node any, path []string, value any, removeIndex *int) {
	t.Helper()
	for _, step := range path[:len(path)-1] {
		node = child(t, node, step)
	}
	last := path[len(path)-1]
	switch parent := node.(type) {
	case map[string]any:
		if removeIndex != nil {
			items := parent[last].([]any)
			parent[last] = slices.Delete(items, *removeIndex, *removeIndex+1)
			return
		}
		parent[last] = value
	case []any:
		parent[index(t, last)] = value
	}
}

func child(t *testing.T, node any, step string) any {
	t.Helper()
	if items, ok := node.([]any); ok {
		return items[index(t, step)]
	}
	return node.(map[string]any)[step]
}

func index(t *testing.T, step string) int {
	t.Helper()
	n, err := json.Number(step).Int64()
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// The pair is judged before the fields, so a complete document of the other pair is a mismatch.
func TestTheResultPairIsComparedBeforeTheFields(t *testing.T) {
	v := loadOracleV2(t)
	withPin := func(pin normalizationrun.ResultPin) map[string]any {
		document := v.document(t)
		document["resultSchemaVersion"], document["resultHashSpecificationVersion"] = pin.SchemaVersion,
			pin.HashSpecificationVersion
		return document
	}
	crossed := normalizationrun.ResultPin{SchemaVersion: normalizationrun.ResultPinV2.SchemaVersion,
		HashSpecificationVersion: normalizationrun.ResultPinV1.HashSpecificationVersion}
	without := v.document(t)
	delete(without, SupplementRootField)

	cases := map[string]struct {
		document map[string]any
		pinned   normalizationrun.ResultPin
		want     string
	}{
		"complete V2 on a V1 Run":     {v.document(t), normalizationrun.ResultPinV1, PinMismatch},
		"only the pair says V1":       {withPin(normalizationrun.ResultPinV1), normalizationrun.ResultPinV2, PinMismatch},
		"V1 pair with the supplement": {withPin(normalizationrun.ResultPinV1), normalizationrun.ResultPinV1, SchemaUnsupported},
		"V2 without the supplement":   {without, normalizationrun.ResultPinV2, SchemaUnsupported},
		"crossed pair":                {withPin(crossed), normalizationrun.ResultPinV2, SchemaUnsupported},
		"unknown pair":                {withPin(normalizationrun.ResultPin{SchemaVersion: "V3"}), normalizationrun.ResultPinV2, SchemaUnsupported},
	}
	for name, test := range cases {
		_, _, err := verifyDocument(t, test.document, test.pinned)
		wantCode(t, name, err, test.want)
	}
}

func TestSupplementRowRules(t *testing.T) {
	v := loadOracleV2(t)
	// change edits the oracle's only row, whose first allocation carries the money under test.
	change := func(edit func(row, allocation, fee map[string]any)) any {
		supplement := v.document(t)[SupplementRootField].(map[string]any)
		row := supplement[SupplementRowsField].([]any)[0].(map[string]any)
		allocation := row["allocationEvidence"].([]any)[0].(map[string]any)
		edit(row, allocation, allocation["allocatedFee"].(map[string]any))
		return row
	}
	money := func(amount string, scale string) any {
		return change(func(_, _, fee map[string]any) { fee["amount"], fee["sourceScale"] = amount, json.Number(scale) })
	}
	records := func(ids ...any) any {
		return change(func(_, allocation, _ map[string]any) { allocation["evidenceRecordIds"] = ids })
	}
	outside := func(ids ...any) any {
		return change(func(row, _, _ map[string]any) {
			row["evidenceRecordIds"] = append(row["evidenceRecordIds"].([]any), ids...)
		})
	}
	unallocated := func(ids ...any) any {
		return change(func(row, _, _ map[string]any) {
			row["evidenceRecordIds"], row["allocationEvidence"] = ids, []any{}
		})
	}
	cases := map[string]struct {
		row  any
		want string
	}{
		"oracle row":            {change(func(_, _, _ map[string]any) {}), ""},
		"real zero":             {money("0", "0"), ""},
		"negative":              {money("-0.05", "2"), ""},
		"no allocation":         {unallocated("record-summary-1"), ""},
		"negative zero":         {money("-0", "2"), SchemaUnsupported},
		"trailing zero":         {money("1.50", "2"), SchemaUnsupported},
		"exponent":              {money("1e1", "2"), SchemaUnsupported},
		"longer than its scale": {money("0.001", "2"), SchemaUnsupported},
		"negative scale":        {money("0", "-1"), SchemaUnsupported},
		"fractional scale":      {money("0", "2.0"), SchemaUnsupported},
		"numeric amount": {change(func(_, _, fee map[string]any) { fee["amount"] = json.Number("0") }),
			SchemaUnsupported},
		"no currency":  {change(func(_, _, fee map[string]any) { fee["currency"] = "" }), SchemaUnsupported},
		"missing fee":  {change(func(_, a, _ map[string]any) { delete(a, "allocatedFee") }), SchemaUnsupported},
		"null pnl":     {change(func(_, a, _ map[string]any) { a["allocatedReportedPnl"] = nil }), SchemaUnsupported},
		"extra field":  {change(func(row, _, _ map[string]any) { row["extra"] = "x" }), SchemaUnsupported},
		"flag as text": {change(func(row, _, _ map[string]any) { row["stableEpisodeTimeAvailable"] = "false" }), SchemaUnsupported},
		"no unit evidence": {change(func(row, _, _ map[string]any) { row["evidenceRecordIds"] = []any{} }),
			SchemaUnsupported},
		"unordered evidence":      {records("record-pnl-1", "record-fee-1", "record-synthetic-1"), SchemaUnsupported},
		"repeated evidence":       {records("record-fee-1", "record-fee-1", "record-synthetic-1"), ItemConflict},
		"no evidence":             {records(), SchemaUnsupported},
		"two records":             {records("record-fee-1", "record-pnl-1"), EvidenceInvalid},
		"record outside the unit": {records("record-absent", "record-fee-1", "record-pnl-1"), EvidenceInvalid},
		"unordered allocations": {change(func(row, _, _ map[string]any) {
			slices.Reverse(row["allocationEvidence"].([]any))
		}), SchemaUnsupported},
		"repeated allocation": {change(func(row, a, _ map[string]any) { row["allocationEvidence"] = []any{a, a} }),
			ItemConflict},
		"one record outside the allocations":  {outside("record-zzz-1"), ""},
		"two records outside the allocations": {outside("record-zzz-1", "record-zzz-2"), EvidenceInvalid},
		"no allocation and two records":       {unallocated("record-summary-1", "record-summary-2"), EvidenceInvalid},
	}
	for name, test := range cases {
		wantCode(t, name, checkSupplementRow(test.row), test.want)
	}
}

func TestTheSupplementIsStagedAsReceived(t *testing.T) {
	row := map[string]any{"reviewUnitId": "unit", "allocationEvidence": []any{map[string]any{"amount": "1.50"}}}
	item, err := NewStagedItem(AnalyticsInputSupplementRows, row)
	if err != nil || item.Identity != "unit" || !strings.Contains(item.JSON, `"amount":"1.50"`) {
		t.Fatal(item, err)
	}
	_, err = NewStagedItem(AnalyticsInputSupplementRows, map[string]any{"reviewUnitId": ""})
	wantCode(t, "no identity", err, SchemaUnsupported)
	_, err = NewStagedItem(AnalyticsInputSupplementRows, "unit")
	wantCode(t, "not an object", err, SchemaUnsupported)
	_, err = NewStagedItem(AnalyticsInputSupplementRows,
		map[string]any{"reviewUnitId": "unit", "sourceScale": json.Number("-1")})
	wantCode(t, "number outside the canonical form", err, SchemaUnsupported)
}

func TestAnEmptySupplementHashesItsEmptyArray(t *testing.T) {
	v := verification{stage: rowStage{}}
	got, err := v.objectHash(map[string]any{"schemaVersion": supplementSchema, SupplementRowsField: []any{}},
		map[string]string{SupplementRowsField: AnalyticsInputSupplementRows})
	if err != nil || got != "b6eb757705fa0c70582029e2e9d3301cc47b08c6a820c6a97698cea99a2429de" {
		t.Fatal(got, err)
	}
}

// A stage without the reference checks must not verify V2; that is not a judgment about the result.
func TestAStageWithoutReferenceChecksRefusesV2(t *testing.T) {
	v := loadOracleV2(t)
	document := v.document(t)
	expected := expectationOf(t, document, normalizationrun.ResultPinV2)
	base, stage, err := stageDocument(t, document)
	if err != nil {
		t.Fatal(err)
	}
	_, err = VerifyStaged(base, struct{ Stage }{stage}, expected)
	if _, safe := ResultCode(err); err == nil || safe {
		t.Fatal(err)
	}
}
