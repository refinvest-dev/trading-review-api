package importcreate_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/testsupport"
)

// The changes below break a stored row directly, so no hash speaks for the reference checks.

func changeRows(section, identity, json string) string {
	return `UPDATE trading_normalization_staged_items SET item_json=` + json + ` WHERE section_type='` + section +
		`' AND item_identity='` + identity + `'`
}

func changeRecord(id, json string) string { return changeRows(sectionCanonicalRecords, id, json) }

func changeRow(json string) string {
	return changeRows(sectionSupplementRows, "unit-synthetic-1", json)
}

func changeUnit(json string) string { return changeRows(sectionReviewUnits, "unit-synthetic-1", json) }

func setField(path, value string) string {
	return `jsonb_set(item_json,'{` + path + `}','` + value + `')`
}

func dropField(path string) string { return `item_json #- '{` + path + `}'` }

// addRecord copies a stored record under another ID.
func addRecord(id, from, change string) string {
	return `INSERT INTO trading_normalization_staged_items (run_id,section_type,item_identity,item_sha256,item_json)
SELECT run_id,section_type,'` + id + `',item_sha256,item_json||'{"recordId":"` + id + `"}'||'` + change + `'
FROM trading_normalization_staged_items WHERE section_type='` + sectionCanonicalRecords + `' AND item_identity='` + from + `'`
}

func listInUnitEvidence(id string) string {
	return changeRow(`jsonb_set(item_json,'{evidenceRecordIds}',(item_json->'evidenceRecordIds')||'"` + id + `"')`)
}

// allocationEvidence replaces the three records of one supplement allocation.
func allocationEvidence(index int, ids string) string {
	return changeRow(setField("allocationEvidence,"+strconv.Itoa(index)+",evidenceRecordIds", ids))
}

// secondPublicAllocation repeats the first public allocation of the unit under the same ID with another record.
func secondPublicAllocation(record string) string {
	return changeUnit(`jsonb_set(item_json,'{allocations}',(item_json->'allocations')
  ||jsonb_set(item_json->'allocations'->0,'{recordId}','"` + record + `"'))`)
}

func onRecords(change string, ids ...string) []string {
	out := []string{}
	for _, id := range ids {
		out = append(out, changeRecord(id, change))
	}
	return out
}

// addRow stores one more item of a section.
func addRow(section, id, json string) string {
	return `INSERT INTO trading_normalization_staged_items (run_id,section_type,item_identity,item_sha256,item_json)
SELECT run_id,'` + section + `','` + id + `',item_sha256,'` + json + `'
FROM trading_normalization_staged_items WHERE section_type='` + sectionCanonicalRecords +
		`' AND item_identity='record-synthetic-1'`
}

func addMatch(id, json string) string { return addRow(sectionReconciliationMatches, id, json) }

func addIssue(id, json string) string { return addRow(sectionReconciliationIssues, id, json) }

// naming writes the references of a match or an issue.
func naming(record, unit string, candidates ...string) string {
	return `{"summaryRecordId":"` + record + `","reviewUnitId":"` + unit + `","candidateReviewUnitIds":[` +
		quoted(candidates) + `],"evidenceRecordIds":[]}`
}

func quoted(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	return `"` + strings.Join(ids, `","`) + `"`
}

// namingSummary names the first summary and, in the given form, the candidates.
func namingSummary(candidates string) string {
	return `{"summaryRecordId":"record-summary-1","candidateReviewUnitIds":` + candidates + `,"evidenceRecordIds":[]}`
}

// listSummary adds a position summary to the evidence of the unit.
func listSummary(id string) []string {
	return []string{addRecord(id, "record-synthetic-1", `{"recordType":"VENUE_POSITION_SUMMARY"}`), listInUnitEvidence(id)}
}

// secondUnit adds a unit without allocations whose evidence is the given record.
func secondUnit(record string) []string {
	return []string{
		`INSERT INTO trading_normalization_staged_items (run_id,section_type,item_identity,item_sha256,item_json)
SELECT run_id,section_type,'unit-synthetic-2',item_sha256,item_json||'{"reviewUnitId":"unit-synthetic-2","allocations":[]}'
FROM trading_normalization_staged_items WHERE section_type='` + sectionReviewUnits + `'`,
		`INSERT INTO trading_normalization_staged_items (run_id,section_type,item_identity,item_sha256,item_json)
SELECT run_id,section_type,'unit-synthetic-2',item_sha256,item_json||'{"reviewUnitId":"unit-synthetic-2",` +
			`"allocationEvidence":[],"evidenceRecordIds":["` + record + `"]}'
FROM trading_normalization_staged_items WHERE section_type='` + sectionSupplementRows +
			`' AND item_identity='unit-synthetic-1'`,
	}
}

// Each case names the answer of both checks: the supplement code, empty when it passes, and whether the evidence
// references are invalid.
func TestStagedReferenceChecks(t *testing.T) {
	r := newResultV2Rig(t, nil)
	// The pause keeps the verified stage for the cases to change.
	r.pause(t, true)
	r.mustReceive(t, true)
	if got := r.received(t); got.staging != "VALIDATED" {
		t.Fatalf("%+v", got)
	}
	var run, terms string
	if err := r.pool.QueryRow(r.ctx, `SELECT id::text,instrument_terms_json::text FROM trading_normalization_runs`).
		Scan(&run, &terms); err != nil {
		t.Fatal(err)
	}
	var artifact string
	if err := r.pool.QueryRow(r.ctx, `SELECT item_json->>'coreArtifactId' FROM trading_normalization_staged_items
WHERE section_type=$1 LIMIT 1`, sectionSourceEvidenceSnapshots).Scan(&artifact); err != nil {
		t.Fatal(err)
	}
	artifactID, err := strconv.ParseInt(artifact, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	artifacts := []normalizationrun.ArtifactInput{{Role: "TRADE_HISTORY", ID: artifactID}}
	// An explained summary, which the unit names and no allocation does, so that only the unit's evidence reads it.
	r.exec(t, addRecord("record-extra", "record-synthetic-1",
		`{"sourceExecutionKey":"execution-extra","recordType":"VENUE_POSITION_SUMMARY"}`))
	r.exec(t, listInUnitEvidence("record-extra"))
	r.exec(t, addMatch("match-extra", naming("record-extra", "unit-synthetic-1")))
	r.exec(t, `CREATE TABLE staged_fixture AS SELECT * FROM trading_normalization_staged_items`)

	const invalid = codeEvidenceInvalid
	allKeys := []string{"record-synthetic-1", "record-fee-1", "record-pnl-1"}
	for name, tc := range map[string]struct {
		changes    []string
		terms      string
		supplement string
		evidence   bool
	}{
		"unchanged": {},

		// Records point at a snapshot and carry a record hash.
		"record of an unknown snapshot": {changes: []string{changeRecord("record-fee-1",
			setField("sourceEvidenceSnapshotId", `"none"`))}, evidence: true},
		"record without a snapshot": {changes: []string{changeRecord("record-fee-1",
			dropField("sourceEvidenceSnapshotId"))}, evidence: true},
		"record hash of another form": {changes: []string{changeRecord("record-fee-1",
			setField("recordHash", `"x"`))}, evidence: true},
		"record hash in upper case": {changes: []string{changeRecord("record-fee-1",
			`jsonb_set(item_json,'{recordHash}',to_jsonb(upper(item_json->>'recordHash')||'A'))`)}, evidence: true},
		// The reader requires the field; this check does not.
		"record without a hash":  {changes: []string{changeRecord("record-fee-1", dropField("recordHash"))}},
		"snapshot of no record":  {changes: []string{changeRecord("record-fee-1", setField("sourceEvidenceSnapshotId", `"evidence-synthetic-2"`))}},
		"snapshot taken away":    {changes: []string{`DELETE FROM trading_normalization_staged_items WHERE item_identity='evidence-synthetic-2'`}, evidence: true},
		"no record and snapshot": {changes: []string{`DELETE FROM trading_normalization_staged_items WHERE section_type='SOURCE_EVIDENCE_SNAPSHOTS'`}, evidence: true},

		// The unit's evidence is records of this result for the unit's instrument.
		"unit evidence unknown": {changes: []string{listInUnitEvidence("record-zzz")}, supplement: invalid},
		"unit evidence of another instrument": {changes: []string{changeRecord("record-extra",
			setField("instrumentId", `"other"`))}, supplement: invalid},
		"unit evidence without an instrument": {changes: []string{changeRecord("record-extra",
			dropField("instrumentId"))}, supplement: invalid},
		"unit without an instrument": {changes: []string{changeUnit(dropField("instrumentId"))},
			supplement: invalid},

		// What no allocation names is a position summary.
		"execution of no allocation": {changes: []string{changeRecord("record-extra",
			setField("recordType", `"EXECUTION"`))}, supplement: invalid},
		"fee of no allocation": {changes: []string{changeRecord("record-extra",
			setField("recordType", `"FEE"`))}, supplement: invalid},
		"record of no type and no allocation": {changes: []string{changeRecord("record-extra",
			dropField("recordType"))}, supplement: invalid},
		"record of the allocation of another unit": {changes: secondUnit("record-fee-1"),
			supplement: invalid},

		// The three records are the allocation's execution, its fee and its PnL.
		"allocation of an unknown record": {changes: []string{changeUnit(setField("allocations,0,recordId", `"none"`))},
			supplement: invalid, evidence: true},
		"allocation without a record": {changes: []string{changeUnit(dropField("allocations,0,recordId"))},
			supplement: invalid, evidence: true},
		"allocation of a fee": {changes: []string{changeUnit(setField("allocations,0,recordId", `"record-fee-1"`))},
			supplement: invalid},
		"execution outside the evidence": {changes: []string{changeUnit(setField("allocations,0,recordId",
			`"record-execution-2"`))}, supplement: invalid},
		"execution without a type": {changes: []string{changeRecord("record-synthetic-1", dropField("recordType"))},
			supplement: invalid},
		"empty execution key": {changes: onRecords(setField("sourceExecutionKey", `""`), allKeys...),
			supplement: invalid},
		"no execution key": {changes: onRecords(dropField("sourceExecutionKey"), allKeys...), supplement: invalid},
		"no instrument anywhere": {changes: append(onRecords(dropField("instrumentId"), "record-execution-2",
			"record-extra", "record-fee-1", "record-fee-2", "record-pnl-1", "record-pnl-2", "record-synthetic-1"),
			changeUnit(dropField("instrumentId"))), supplement: invalid},
		"fee of another execution": {changes: []string{changeRecord("record-fee-1",
			setField("sourceExecutionKey", `"other"`))}, supplement: invalid},
		"two fees": {changes: []string{allocationEvidence(0,
			`["record-fee-1","record-fee-2","record-synthetic-1"]`)}, supplement: invalid},
		"a fourth record": {changes: []string{addRecord("record-fee-3", "record-fee-1", `{}`),
			listInUnitEvidence("record-fee-3"),
			allocationEvidence(0, `["record-fee-1","record-fee-3","record-pnl-1","record-synthetic-1"]`)},
			supplement: invalid},
		"a fee named twice": {changes: []string{allocationEvidence(0,
			`["record-fee-1","record-fee-1","record-pnl-1","record-synthetic-1"]`)}, supplement: invalid},
		"no evidence for the allocation": {changes: []string{allocationEvidence(0, `[]`)}, supplement: invalid},
		"no evidence list for the allocation": {changes: []string{changeRow(
			dropField("allocationEvidence,0,evidenceRecordIds"))}, supplement: invalid},
		// Every public allocation of an ID is compared, though only the later check refuses the repetition itself.
		"allocation repeated": {changes: []string{secondPublicAllocation("record-synthetic-1")}, evidence: true},
		"allocation repeated with another record": {changes: []string{secondPublicAllocation("none")},
			supplement: invalid, evidence: true},

		// Currencies follow the records, and the PnL currency also the instrument's settlement asset.
		"fee currency": {changes: []string{changeRecord("record-fee-1", setField("sourceAmount,currency", `"BTC"`))},
			supplement: invalid},
		"fee without an amount": {changes: []string{changeRecord("record-fee-1", dropField("sourceAmount"))},
			supplement: invalid},
		"pnl currency": {changes: []string{changeRecord("record-pnl-1", setField("realizedPnl,currency", `"BTC"`))},
			supplement: invalid},
		"pnl without an amount": {changes: []string{changeRecord("record-pnl-1", dropField("realizedPnl"))},
			supplement: invalid},
		"currency of an unnamed record": {changes: []string{changeRecord("record-extra",
			setField("sourceAmount", `{"currency":"BTC"}`))}},
		"other settlement asset": {terms: `jsonb_set(instrument_terms_json,'{0,settlementAsset}','"BUSD"')`,
			supplement: invalid},
		"instrument without terms": {terms: `jsonb_set(instrument_terms_json,'{0,instrumentId}','"other"')`,
			supplement: invalid},
		"no currency on any side": {changes: []string{
			changeRecord("record-pnl-1", dropField("realizedPnl,currency")),
			changeUnit(setField("allocations,0,allocatedReportedPnl", `null`)),
			changeRow(dropField("allocationEvidence,0,allocatedReportedPnl,currency"))},
			terms: `instrument_terms_json #- '{0,settlementAsset}'`, supplement: invalid},

		// Allocations name their unit and an existing record.
		"allocation of another unit": {changes: []string{changeUnit(setField("allocations,0,reviewUnitId",
			`"unit-other"`))}, evidence: true},
		"allocation without a unit": {changes: []string{changeUnit(dropField("allocations,0,reviewUnitId"))},
			evidence: true},
		"allocation with an empty ID": {changes: []string{changeUnit(setField("allocations,0,allocationId", `""`))},
			supplement: invalid, evidence: true},
		"allocation without an ID": {changes: []string{changeUnit(dropField("allocations,0,allocationId"))},
			supplement: invalid, evidence: true},
		"allocation with a null record": {changes: []string{changeUnit(setField("allocations,0,recordId", `null`))},
			supplement: invalid, evidence: true},
		"allocation naming a unit as its record": {changes: []string{changeUnit(setField("allocations,0,recordId",
			`"unit-synthetic-1"`))}, supplement: invalid, evidence: true},

		// A match names records and units of the result.
		"match": {changes: []string{addMatch("match-1", naming("record-pnl-1", "unit-synthetic-1", "unit-synthetic-1"))}},
		"two matches of one record": {changes: []string{
			addMatch("match-1", naming("record-pnl-1", "unit-synthetic-1")),
			addMatch("match-2", naming("record-pnl-1", "unit-synthetic-1"))}},
		"match without a unit or lists": {changes: []string{addMatch("match-1", `{"summaryRecordId":"record-pnl-1"}`)}},
		"match with a null unit": {changes: []string{addMatch("match-1",
			`{"summaryRecordId":"record-pnl-1","reviewUnitId":null,"candidateReviewUnitIds":[],"evidenceRecordIds":[]}`)}},
		"match of an unknown summary": {changes: []string{addMatch("match-1", naming("none", "unit-synthetic-1"))},
			evidence: true},
		"match without a summary": {changes: []string{addMatch("match-1", `{"reviewUnitId":"unit-synthetic-1"}`)},
			evidence: true},
		"match with a null summary": {changes: []string{addMatch("match-1", `{"summaryRecordId":null}`)},
			evidence: true},
		"match naming a unit as its summary": {changes: []string{addMatch("match-1",
			naming("unit-synthetic-1", "unit-synthetic-1"))}, evidence: true},
		"match of an unknown unit": {changes: []string{addMatch("match-1", naming("record-pnl-1", "none"))},
			evidence: true},
		"match naming a record as its unit": {changes: []string{addMatch("match-1",
			naming("record-pnl-1", "record-pnl-1"))}, evidence: true},
		"match of an unknown candidate": {changes: []string{addMatch("match-1",
			naming("record-pnl-1", "unit-synthetic-1", "unit-synthetic-1", "none"))}, evidence: true},
		"match with a null candidate": {changes: []string{addMatch("match-1",
			`{"summaryRecordId":"record-pnl-1","candidateReviewUnitIds":[null]}`)}, evidence: true},
		"match of known evidence": {changes: []string{addMatch("match-1",
			`{"summaryRecordId":"record-pnl-1","evidenceRecordIds":["record-fee-1","record-pnl-1"]}`)}},
		"match of unknown evidence": {changes: []string{addMatch("match-1",
			`{"summaryRecordId":"record-pnl-1","evidenceRecordIds":["record-fee-1","none"]}`)}, evidence: true},
		"match with null evidence": {changes: []string{addMatch("match-1",
			`{"summaryRecordId":"record-pnl-1","evidenceRecordIds":[null]}`)}, evidence: true},
		"one match of two broken": {changes: []string{
			addMatch("match-1", naming("record-pnl-1", "unit-synthetic-1")),
			addMatch("match-2", naming("none", "unit-synthetic-1"))}, evidence: true},

		// A position summary among the unit's evidence is explained by one row that names the record and the unit.
		"summary of no unit": {changes: []string{
			addRecord("record-summary-1", "record-synthetic-1", `{"recordType":"VENUE_POSITION_SUMMARY"}`)}},
		"unexplained summary": {changes: listSummary("record-summary-1"), supplement: invalid},
		"summary of a match": {changes: append(listSummary("record-summary-1"),
			addMatch("match-1", naming("record-summary-1", "unit-synthetic-1")))},
		"summary of a candidate match": {changes: append(listSummary("record-summary-1"),
			addMatch("match-1", namingSummary(`["unit-synthetic-1"]`)))},
		"summary of an issue": {changes: append(listSummary("record-summary-1"),
			addIssue("issue-1", naming("record-summary-1", "unit-synthetic-1")))},
		"summary of a candidate issue": {changes: append(listSummary("record-summary-1"),
			addIssue("issue-1", namingSummary(`["unit-synthetic-1"]`)))},
		"summary explained twice": {changes: append(listSummary("record-summary-1"),
			addMatch("match-1", naming("record-summary-1", "unit-synthetic-1", "unit-synthetic-1")),
			addIssue("issue-1", naming("record-summary-1", "unit-synthetic-1")))},
		"summary of a match of another unit": {changes: append(listSummary("record-summary-1"),
			addMatch("match-1", naming("record-summary-1", "none"))), supplement: invalid, evidence: true},
		"match of another summary": {changes: append(listSummary("record-summary-1"),
			addMatch("match-1", naming("record-pnl-1", "unit-synthetic-1"))), supplement: invalid},
		"summary and unit in two rows": {changes: append(listSummary("record-summary-1"),
			addMatch("match-1", naming("record-summary-1", "")),
			addIssue("issue-1", naming("record-pnl-1", "unit-synthetic-1"))), supplement: invalid, evidence: true},
		"issue without a summary": {changes: append(listSummary("record-summary-1"),
			addIssue("issue-1", `{"reviewUnitId":"unit-synthetic-1","evidenceRecordIds":[]}`)), supplement: invalid},
		// Nothing checks the form of an issue's candidates: a string or a key names the unit, as jsonb_exists reads it.
		"candidate as a string": {changes: append(listSummary("record-summary-1"),
			addIssue("issue-1", namingSummary(`"unit-synthetic-1"`)))},
		"candidate as a key": {changes: append(listSummary("record-summary-1"),
			addIssue("issue-1", namingSummary(`{"unit-synthetic-1":0}`)))},
		"candidate as a value": {changes: append(listSummary("record-summary-1"),
			addIssue("issue-1", namingSummary(`{"0":"unit-synthetic-1"}`))), supplement: invalid},
		"candidate in a nested array": {changes: append(listSummary("record-summary-1"),
			addIssue("issue-1", namingSummary(`[["unit-synthetic-1"]]`))), supplement: invalid},
		"candidate null": {changes: append(listSummary("record-summary-1"),
			addIssue("issue-1", namingSummary(`null`))), supplement: invalid},
		"summary of two units": {changes: slices.Concat(listSummary("record-summary-1"), secondUnit("record-summary-1"),
			[]string{addMatch("match-1", naming("record-summary-1", "unit-synthetic-1"))}), supplement: invalid},
		"summary of two candidates": {changes: slices.Concat(listSummary("record-summary-1"),
			secondUnit("record-summary-1"),
			[]string{addMatch("match-1", namingSummary(`["unit-synthetic-1","unit-synthetic-2"]`))})},
		"summaries explained for each other's unit": {changes: slices.Concat(listSummary("record-summary-1"),
			[]string{addRecord("record-summary-2", "record-synthetic-1", `{"recordType":"VENUE_POSITION_SUMMARY"}`)},
			secondUnit("record-summary-2"), []string{
				addMatch("match-1", naming("record-summary-1", "unit-synthetic-2")),
				addMatch("match-2", naming("record-summary-2", "unit-synthetic-1"))}), supplement: invalid},
	} {
		t.Run(name, func(t *testing.T) {
			r.exec(t, `DELETE FROM trading_normalization_staged_items`)
			r.exec(t, `INSERT INTO trading_normalization_staged_items SELECT * FROM staged_fixture`)
			r.exec(t, `UPDATE trading_normalization_runs SET instrument_terms_json=$1::jsonb`, terms)
			for _, change := range tc.changes {
				r.exec(t, change)
			}
			if tc.terms != "" {
				r.exec(t, `UPDATE trading_normalization_runs SET instrument_terms_json=`+tc.terms)
			}

			results := testsupport.NewResults(r.pool)
			err := results.Stage(r.ctx, run).(interface{ CheckSupplementReferences() error }).CheckSupplementReferences()
			code, known := testsupport.ResultCode(err)
			if (err != nil && !known) || code != tc.supplement {
				t.Errorf("supplement = %v; want %q", err, tc.supplement)
			}
			refused, err := results.InvalidEvidence(r.ctx, run, artifacts)
			if err != nil || refused != tc.evidence {
				t.Errorf("evidence = %v, %v; want %v", refused, err, tc.evidence)
			}
		})
	}
}
