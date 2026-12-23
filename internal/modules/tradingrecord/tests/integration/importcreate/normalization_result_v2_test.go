package importcreate_test

import (
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

const vectorV2Path = "../../../normalization/internal/domain/testdata/result-integrity-v2.json"

// storeAsV2 rewrites the admitted Run, before anything is sent, into the V2 Run a V2 admission would write: the
// pair, the keys that bind it, and the V2 oracle's instrument in the pinned terms and the input identity. Admission
// itself still writes V1 only.
func storeAsV2(t *testing.T, r dispatchRig) {
	t.Helper()
	r.exec(t, `UPDATE trading_normalization_runs SET
  instrument_terms_json=replace(instrument_terms_json::text,'instrument-example','instrument-synthetic-1')::jsonb,
  input_identity_json=replace(input_identity_json::text,'instrument-example','instrument-synthetic-1')::jsonb,
  target_version_set_json=replace(target_version_set_json::text,'instrument-example','instrument-synthetic-1')::jsonb`)
	bindRunKeys(t, r, normalizationrun.ResultPinV2)
}

// bindRunKeys recomputes the keys of an admitted Run whose stored documents were rewritten, and stores the result
// pair they bind.
func bindRunKeys(t *testing.T, r dispatchRig, pin normalizationrun.ResultPin) {
	t.Helper()
	var run, token, identity, versions string
	var owner, generation int64
	if err := r.pool.QueryRow(r.ctx, `SELECT id::text,attempt_token::text,input_identity_json::text,
  target_version_set_json->>'versionSetHash',owner_member_id,deletion_generation FROM trading_normalization_runs`).
		Scan(&run, &token, &identity, &versions, &owner, &generation); err != nil {
		t.Fatal(err)
	}
	decoded, err := canonicaljson.Decode(identity)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint, err := canonicaljson.Hash(decoded)
	if err != nil {
		t.Fatal(err)
	}
	logical, err := normalizationrun.LogicalKey(owner, fingerprint, generation, pin)
	if err != nil {
		t.Fatal(err)
	}
	computeKey, err := normalizationrun.ComputeKey(run, logical, token, versions, generation)
	if err != nil {
		t.Fatal(err)
	}
	r.exec(t, `UPDATE trading_normalization_runs SET input_fingerprint=$1,logical_key=$2,result_schema_version=$3,
  result_hash_specification_version=$4`, fingerprint, logical, pin.SchemaVersion, pin.HashSpecificationVersion)
	r.exec(t, `UPDATE trading_normalization_dispatches SET compute_key=$1,result_schema_version=$2,
  result_hash_specification_version=$3`, computeKey, pin.SchemaVersion, pin.HashSpecificationVersion)
}

type vectorV2 struct {
	Payload json.RawMessage `json:"terminalPayload"`
	Invalid []struct {
		ID       string `json:"id"`
		Code     string `json:"expectedCode"`
		Mutation struct {
			Path        string `json:"path"`
			Value       any    `json:"value"`
			RemoveIndex *int   `json:"removeIndex"`
		} `json:"mutation"`
	} `json:"invalidCases"`
}

func loadVectorV2(t *testing.T) vectorV2 {
	t.Helper()
	raw, err := os.ReadFile(vectorV2Path)
	if err != nil {
		t.Fatal(err)
	}
	var v vectorV2
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// newResultV2Rig serves the V2 oracle, bound to the submitted job, to the receiver of a stored V2 Run.
func newResultV2Rig(t *testing.T, edit func(object), prepare ...func(*testing.T, dispatchRig)) resultRig {
	t.Helper()
	r := newResultRig(t, append([]func(*testing.T, dispatchRig){storeAsV2}, prepare...)...)
	create := r.compute.requests()[0]
	jobID := r.current(t).job
	decoded, err := canonicaljson.Decode(string(loadVectorV2(t).Payload))
	if err != nil {
		t.Fatal(err)
	}
	document := decoded.(object)
	if edit != nil {
		edit(document)
	}
	r.results.document = rebind(t, document, create, jobID, r.jobs.job(jobID).token)
	r.results.payload = encode(t, r.results.document)
	return r
}

func unitRow(d object) object {
	return d["analyticsInputSupplement"].(object)["reviewUnitEngineInputs"].([]any)[0].(object)
}

func allocationRow(d object, index int) object {
	return unitRow(d)["allocationEvidence"].([]any)[index].(object)
}

func recordOf(d object, id string) object {
	for _, record := range items(d["canonicalRecords"]) {
		if record["recordId"] == id {
			return record
		}
	}
	panic("unknown record " + id)
}

// declare changes the item count the descriptor announces for a section, which only caps what is staged.
func declare(d object, section string, count string) {
	for _, digest := range items(d["sectionDigests"]) {
		if digest["sectionType"] == section {
			digest["itemCount"] = json.Number(count)
		}
	}
}

// addSummary attaches a position summary record to the unit's evidence.
func addSummary(d object) {
	summary := maps(recordOf(d, "record-synthetic-1"))
	summary["recordId"], summary["recordType"] = "record-summary-1", "VENUE_POSITION_SUMMARY"
	d["canonicalRecords"] = append(d["canonicalRecords"].([]any), summary)
	declare(d, sectionCanonicalRecords, "7")
	row := unitRow(d)
	evidence := append(row["evidenceRecordIds"].([]any), "record-summary-1")
	slices.SortFunc(evidence, func(a, b any) int {
		switch {
		case a.(string) < b.(string):
			return -1
		case a.(string) > b.(string):
			return 1
		}
		return 0
	})
	row["evidenceRecordIds"] = evidence
}

func TestResultV2StageIsVerified(t *testing.T) {
	r := newResultV2Rig(t, nil)
	// The pause keeps the verified stage, which publication would discard.
	r.pause(t, true)
	r.mustReceive(t, true)
	got := r.received(t)
	if got.staging != "VALIDATED" || got.dispatch != "RESULT_READY" || got.failure != "" ||
		got.last != "NORMALIZATION_TRANSITION_PAUSED" {
		t.Fatalf("%+v", got)
	}
	var singletons, rows int
	if err := r.pool.QueryRow(r.ctx, `
SELECT count(*) FILTER (WHERE section_type=$1),count(*) FILTER (WHERE section_type=$2)
FROM trading_normalization_staged_items`, normalizationrun.AnalyticsInputSupplement, sectionSupplementRows).
		Scan(&singletons, &rows); err != nil || singletons != 1 || rows != 1 {
		t.Fatal(singletons, rows, err)
	}
	r.mustHaveNoSpool(t)
}

func TestResultV2ContextInvalidCases(t *testing.T) {
	for _, invalid := range loadVectorV2(t).Invalid {
		t.Run(invalid.ID, func(t *testing.T) {
			r := newResultV2Rig(t, func(d object) {
				applyMutation(t, d, invalid.Mutation.Path, invalid.Mutation.Value, invalid.Mutation.RemoveIndex)
			})
			r.mustReceive(t, true)
			r.mustFail(t, invalid.Code)
		})
	}
}

// Each case breaks one rule. No hash is recomputed for the change, so a hash-only check would report another code.
func TestResultV2RowsAndReferencesAreRefused(t *testing.T) {
	const invalid, schema = codeEvidenceInvalid, codeSchemaUnsupported
	supplement := func(d object) object { return d["analyticsInputSupplement"].(object) }
	appendRow := func(d object, id string) {
		row := maps(unitRow(d))
		row["reviewUnitId"] = id
		supplement(d)["reviewUnitEngineInputs"] = append(supplement(d)["reviewUnitEngineInputs"].([]any), row)
	}
	evidence := func(ids ...any) func(object) {
		return func(d object) { allocationRow(d, 0)["evidenceRecordIds"] = ids }
	}
	for name, tc := range map[string]struct {
		edit func(object)
		want string
	}{
		"null supplement":      {func(d object) { d["analyticsInputSupplement"] = "x" }, schema},
		"rows not an array":    {func(d object) { supplement(d)["reviewUnitEngineInputs"] = object{} }, schema},
		"unknown member":       {func(d object) { supplement(d)["extra"] = "x" }, schema},
		"other schema version": {func(d object) { supplement(d)["schemaVersion"] = "x" }, schema},
		"identical row twice":  {func(d object) { appendRow(d, "unit-synthetic-1") }, codeItemConflict},
		"rows out of order":    {func(d object) { appendRow(d, "unit-a") }, schema},
		"row beyond the units": {func(d object) { appendRow(d, "unit-z") }, invalid},
		"row of another unit":  {func(d object) { unitRow(d)["reviewUnitId"] = "unit-other" }, invalid},
		"no row at all":        {func(d object) { supplement(d)["reviewUnitEngineInputs"] = []any{} }, invalid},
		"unit evidence unknown": {func(d object) {
			unitRow(d)["evidenceRecordIds"] = append(unitRow(d)["evidenceRecordIds"].([]any), "record-zzz")
		}, invalid},
		"evidence of another instrument": {func(d object) { recordOf(d, "record-pnl-2")["instrumentId"] = "other" },
			invalid},
		"two fees":                 {evidence("record-fee-1", "record-fee-2", "record-synthetic-1"), invalid},
		"fee of another execution": {evidence("record-fee-2", "record-pnl-1", "record-synthetic-1"), invalid},
		"fee currency": {func(d object) {
			recordOf(d, "record-fee-1")["sourceAmount"].(object)["currency"] = "BTC"
		}, invalid},
		"pnl currency": {func(d object) {
			recordOf(d, "record-pnl-1")["realizedPnl"].(object)["currency"] = "BTC"
		}, invalid},
		"one allocation in two units": {func(d object) {
			manifest := d["reconciliationManifest"].(object)
			unit := maps(items(manifest["reviewUnits"])[0])
			unit["reviewUnitId"] = "unit-z"
			manifest["reviewUnits"] = append(manifest["reviewUnits"].([]any), unit)
			appendRow(d, "unit-z")
			declare(d, sectionReviewUnits, "2")
			d["counts"].(object)["reviewUnitCount"] = json.Number("2")
		}, codeItemConflict},
		"unexplained summary": {addSummary, invalid},
		// A match that names the summary and the unit passes the references; the added record then shows in the counts.
		"explained summary": {func(d object) {
			addSummary(d)
			d["reconciliationManifest"].(object)["reconciliationMatches"] = []any{object{"matchId": "match-1",
				"summaryRecordId": "record-summary-1", "reviewUnitId": "unit-synthetic-1",
				"candidateReviewUnitIds": []any{}, "evidenceRecordIds": []any{}, "deltas": []any{}}}
			declare(d, sectionReconciliationMatches, "1")
		}, codeCountMismatch},
	} {
		t.Run(name, func(t *testing.T) {
			r := newResultV2Rig(t, tc.edit)
			r.mustReceive(t, true)
			r.mustFail(t, tc.want)
		})
	}
}

// The PnL currency is also compared with the settlement asset the Run pinned for the instrument.
func TestResultV2PnLFollowsThePinnedSettlementAsset(t *testing.T) {
	r := newResultV2Rig(t, nil)
	r.exec(t, `UPDATE trading_normalization_runs SET
  instrument_terms_json=replace(instrument_terms_json::text,'"USDT"','"BUSD"')::jsonb`)
	r.mustReceive(t, true)
	r.mustFail(t, codeEvidenceInvalid)
}

// A complete payload of the other pair is a mismatch in both directions, and V1 takes no supplement.
func TestResultPayloadOfTheOtherPair(t *testing.T) {
	pinned := func(pin normalizationrun.ResultPin) func(object) {
		return func(d object) {
			d["resultSchemaVersion"], d["resultHashSpecificationVersion"] = pin.SchemaVersion, pin.HashSpecificationVersion
		}
	}
	t.Run("V2 payload on a V1 Run", func(t *testing.T) {
		r := newResultRig(t)
		// The descriptor keeps the Run's pair and otherwise describes the payload it comes with.
		r.results.document = newResultV2Document(t, r)
		r.results.payload = encode(t, r.results.document)
		r.results.describe = func(d object) {
			pinned(normalizationrun.ResultPinV1)(d)
			d["sectionDigests"] = slices.DeleteFunc(slices.Clone(d["sectionDigests"].([]any)), func(digest any) bool {
				return digest.(object)["sectionType"] == normalizationrun.AnalyticsInputSupplement
			})
		}
		r.mustReceive(t, true)
		r.mustFail(t, codePinMismatch)
	})
	t.Run("V1 payload on a V2 Run", func(t *testing.T) {
		r := newResultRig(t, storeAsV2)
		r.results.describe = pinned(normalizationrun.ResultPinV2)
		r.mustReceive(t, true)
		r.mustFail(t, codePinMismatch)
	})
	t.Run("V1 payload with a supplement", func(t *testing.T) {
		r := newResultRig(t)
		r.results.document["analyticsInputSupplement"] = newResultV2Document(t, r)["analyticsInputSupplement"]
		r.results.payload = encode(t, r.results.document)
		r.mustReceive(t, true)
		r.mustFail(t, codeSchemaUnsupported)
	})
}

// newResultV2Document binds the V2 oracle to the job of a rig without changing what the rig serves.
func newResultV2Document(t *testing.T, r resultRig) object {
	t.Helper()
	decoded, err := canonicaljson.Decode(string(loadVectorV2(t).Payload))
	if err != nil {
		t.Fatal(err)
	}
	jobID := r.current(t).job
	return rebind(t, decoded.(object), r.compute.requests()[0], jobID, r.jobs.job(jobID).token)
}

// applyMutation follows the pointer of an invalid case inside the payload.
func applyMutation(t *testing.T, document object, path string, value any, removeIndex *int) {
	t.Helper()
	steps := strings.Split(strings.TrimPrefix(path, "/terminalPayload/"), "/")
	var node any = document
	for _, step := range steps[:len(steps)-1] {
		if list, ok := node.([]any); ok {
			index, err := strconv.Atoi(step)
			if err != nil {
				t.Fatal(err)
			}
			node = list[index]
			continue
		}
		node = node.(object)[step]
	}
	last := steps[len(steps)-1]
	if list, ok := node.([]any); ok {
		index, err := strconv.Atoi(last)
		if err != nil {
			t.Fatal(err)
		}
		list[index] = value
		return
	}
	parent := node.(object)
	if removeIndex != nil {
		parent[last] = slices.Delete(parent[last].([]any), *removeIndex, *removeIndex+1)
		return
	}
	parent[last] = value
}
