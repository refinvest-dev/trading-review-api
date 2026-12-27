package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"testing/iotest"

	analysis "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

// The hashes the contract fixes for the vectors. The one of V1 is the record of a form that is no longer supported.
const (
	vectorResultHash   = "8ef0b0b6b18a4e8b49ab4b49307c895b6fc599c000a0727fcd26dec17e35ef7c"
	vectorResultHashV1 = "29fc9f6665cfe683c8d1a17be8292ab756a3057306738a06e3f6c752ecc4ff5d"
)

// delivery is a payload around the sections of the contract's vector, with the values it has to agree with.
type delivery struct {
	root       map[string]any
	expected   Expected
	descriptor Descriptor
	references References
}

func delivered(t *testing.T) *delivery {
	t.Helper()

	return deliveredVector(t, "testdata/result-integrity-v2.json", vectorResultHash)
}

func deliveredVector(t *testing.T, path, resultHash string) *delivery {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := canonicaljson.Decode(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	vector := decoded.(map[string]any)
	manifest := vector["resultDigestManifest"].(map[string]any)
	pin, err := canonicaljson.Marshal(manifest["targetVersionSet"])
	if err != nil {
		t.Fatal(err)
	}
	versions, err := analysis.ParseVersionSet(pin)
	if err != nil {
		t.Fatal(err)
	}
	if vector["expectedResultHash"] != resultHash {
		t.Fatal("the copied vector is not the one of the contract")
	}

	inputHash, configHash := manifest["inputHash"].(string), manifest["analysisConfigHash"].(string)
	d := &delivery{
		root: map[string]any{
			"jobId": "job-1", "coreLogicalJobId": "71", "coreAnalysisRunId": "71", "attemptToken": "attempt-1",
			"deletionGeneration": json.Number("0"), "status": "COMPLETED",
			"targetVersionSet": manifest["targetVersionSet"], "analysisConfigHash": configHash, "inputHash": inputHash,
			"inputHashSpecificationVersion":  analysis.InputHashSpecification,
			"resultSchemaVersion":            manifest["resultSchemaVersion"],
			"resultHashSpecificationVersion": manifest["resultHashSpecificationVersion"],
			"counts":                         vector["counts"], "sectionDigests": vector["sectionDigests"],
			"resultDigestManifest": manifest, "evidenceHash": vector["evidenceHash"], "resultHash": resultHash,
			"createdAt": "2026-07-01T00:00:00Z", "terminalAt": "2026-07-01T00:00:01.5Z",
		},
		expected: Expected{RunID: 71, JobID: "job-1", InputHash: inputHash, ConfigHash: configHash,
			VersionSet: versions, AttemptToken: "attempt-1", PayloadID: "payload-1", ResultHash: resultHash,
			MaxPayloadBytes: 1 << 20},
	}
	sections := vector["sections"].(map[string]any)
	for _, kind := range sectionKinds {
		d.root[kind.field] = sections[kind.name]
	}

	catalog := vector["referenceCatalog"].(map[string]any)
	set := func(name string) map[string]bool {
		ids := map[string]bool{}
		for _, id := range catalog[name].([]any) {
			ids[id.(string)] = true
		}
		return ids
	}
	// The catalog does not say what a unit traded. Every entry of the vector with a baseline is of this kind.
	units := map[string]UnitFacts{}
	for id := range set("reviewUnitIds") {
		units[id] = UnitFacts{InstrumentID: "instrument-a", Direction: "LONG"}
	}
	d.references = References{Units: units, Evidence: map[string]UnitEvidence{}, Records: set("recordIds")}
	for _, item := range catalog["allocations"].([]any) {
		allocation := item.(map[string]any)
		id := allocation["reviewUnitId"].(string)
		// The catalog is ordered, gives a unit one record per allocation, and names the evidence after the record.
		evidence, record := d.references.Evidence[id], allocation["recordId"].(string)
		evidence.Allocations = append(evidence.Allocations, allocation["allocationId"].(string))
		evidence.Records = append(evidence.Records, record)
		evidence.Snapshots = append(evidence.Snapshots, "snapshot"+strings.TrimPrefix(record, "record"))
		d.references.Evidence[id] = evidence
	}
	for id, evidence := range d.references.Evidence {
		for _, snapshot := range evidence.Snapshots {
			if !set("sourceEvidenceSnapshotIds")[snapshot] {
				t.Fatal("the catalog has no evidence", snapshot, "of", id)
			}
		}
	}
	d.describe()

	return d
}

// describe makes the descriptor say what the payload says.
func (d *delivery) describe() {
	pin, _ := canonicaljson.Marshal(d.root["targetVersionSet"])
	d.descriptor = Descriptor{JobID: "job-1", LogicalJobID: "71", RunID: "71", PayloadID: "payload-1",
		AttemptToken: "attempt-1", InputHash: d.expected.InputHash,
		InputHashSpecification: analysis.InputHashSpecification, ConfigHash: d.expected.ConfigHash, VersionSet: pin,
		ResultSchemaVersion: analysis.ResultSchemaVersion, ResultHashSpecification: analysis.ResultHashSpecification,
		Counts: d.root["counts"], SectionDigests: d.root["sectionDigests"],
		EvidenceHash: d.root["evidenceHash"].(string), ResultHash: d.root["resultHash"].(string)}
}

// reseal recomputes every count and hash the way Compute would for the changed items, so that only the fault
// under test is left.
func (d *delivery) reseal(t *testing.T) {
	t.Helper()
	sum := func(value any) string {
		hash, err := canonicaljson.Hash(value)
		if err != nil {
			t.Fatal(err)
		}
		return hash
	}
	for _, item := range d.items("metrics") {
		metric := item.(map[string]any)
		delete(metric, "metricHash")
		metric["metricHash"] = sum(metric)
	}
	counts, digests := map[string]any{}, []any{}
	for _, kind := range sectionKinds {
		items := d.items(kind.field)
		counts[kind.count] = number(int64(len(items)))
		digests = append(digests, digestOf(kind, int64(len(items)), sum(items)))
	}
	d.root["counts"], d.root["sectionDigests"] = counts, digests
	d.root["evidenceHash"] = digests[0].(map[string]any)["sectionHash"]
	manifest := d.root["resultDigestManifest"].(map[string]any)
	manifest["counts"], manifest["sectionDigests"] = counts, digests
	d.root["resultHash"] = sum(manifest)
	d.describe()
}

func (d *delivery) items(field string) []any { return d.root[field].([]any) }

func (d *delivery) item(field string, index int) map[string]any {
	return d.items(field)[index].(map[string]any)
}

func (d *delivery) bytes(t *testing.T) []byte {
	t.Helper()
	raw, err := json.Marshal(d.root)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (d *delivery) verify(t *testing.T, payload []byte) (Verified, error) {
	t.Helper()
	// Small reads show that no check depends on how the bytes arrive.
	return Verify(t.Context(), iotest.HalfReader(bytes.NewReader(payload)), d.expected, d.descriptor, d.references)
}

func TestVerifyReproducesEveryDigestOfTheContractVector(t *testing.T) {
	d := delivered(t)
	verified, err := d.verify(t, d.bytes(t))
	if err != nil {
		t.Fatal(err)
	}

	counts, _ := canonicaljson.Marshal(d.root["counts"])
	digests, _ := canonicaljson.Marshal(d.root["sectionDigests"])
	if verified.ResultHash != vectorResultHash || verified.EvidenceHash != d.root["evidenceHash"] ||
		verified.CountsJSON != string(counts) || verified.SectionDigestsJSON != string(digests) {
		t.Fatalf("digests differ: %+v", verified)
	}
	if len(verified.Metrics) != 3 || len(verified.Memberships) != 50 {
		t.Fatalf("%d metrics and %d memberships", len(verified.Metrics), len(verified.Memberships))
	}
	for i, membership := range verified.Memberships {
		source := d.item(fieldMemberships, i)
		reason, _ := source["exclusionReason"].(string)
		want := Membership{ID: source["membershipId"].(string), MetricID: source["metricId"].(string),
			Role: source["role"].(string), UnitID: source["reviewUnitId"].(string), ExclusionReason: reason}
		if membership != want {
			t.Fatalf("membership %+v, want %+v", membership, want)
		}
	}

	classified := 0
	for _, unit := range verified.Units {
		if unit.Classified {
			classified++
		}
	}
	if classified != 10 || len(verified.Units) != 10 {
		t.Fatalf("units: %+v", verified.Units)
	}
	for _, metric := range verified.Metrics {
		for _, private := range []string{"scalarInputs", "relationIds", "membershipIds", "metricHash", "pairs",
			"baselineGroups"} {
			if strings.Contains(metric.JSON, `"`+private+`"`) {
				t.Fatalf("%s is in the projection of %s", private, metric.ID)
			}
		}
	}
}

func TestVerifyNamesTheFirstFailedStep(t *testing.T) {
	const other = "0000000000000000000000000000000000000000000000000000000000000000"
	for _, tc := range []struct {
		name   string
		change func(*delivery)
		// sealed recomputes the hashes after the change.
		sealed bool
		want   string
	}{
		{"unknown root property", func(d *delivery) { d.root["extra"] = "x" }, false, CodeSchema},
		{"missing root property", func(d *delivery) { delete(d.root, "terminalAt") }, false, CodeSchema},
		{"missing section", func(d *delivery) { delete(d.root, fieldRelations) }, false, CodeSchema},
		{"other status", func(d *delivery) { d.root["status"] = "FAILED" }, false, CodeSchema},
		{"unknown item property", func(d *delivery) { d.item(fieldOutcomes, 0)["x"] = "x" }, true, CodeSchema},
		{"unknown enum", func(d *delivery) { d.item(fieldOutcomes, 0)["outcome"] = "DRAW" }, true, CodeSchema},
		{"wrong type", func(d *delivery) { d.item(fieldMetrics, 0)["populationCount"] = "5" }, true, CodeSchema},
		{"NUL in a text", func(d *delivery) { d.item(fieldMetrics, 0)["status"] = "A\x00" }, false, CodeSchema},
		{"other metric version", func(d *delivery) { d.item(fieldMetrics, 0)["definitionVersion"] = "2" }, true, CodeVersionPin},
		{"other result schema", func(d *delivery) { d.root["resultSchemaVersion"] = "V3" }, false, CodeSchema},
		{"other version set", func(d *delivery) {
			set := map[string]any{}
			for name, value := range d.root["targetVersionSet"].(map[string]any) {
				set[name] = value
			}
			set["implementationDigest"] = "sha256:other"
			d.root["targetVersionSet"] = set
		}, false, CodeVersionPin},

		{"noncanonical decimal", func(d *delivery) { d.pair()["lossNotional"] = "1.50" }, true, CodePayloadParse},
		{"reducible rational", func(d *delivery) {
			d.pair()["ratio"] = map[string]any{"numerator": "2", "denominator": "4"}
		}, true, CodePayloadParse},
		{"negative denominator", func(d *delivery) {
			d.pair()["ratio"] = map[string]any{"numerator": "1", "denominator": "-4"}
		}, true, CodePayloadParse},
		{"unsorted section", func(d *delivery) {
			items := d.items(fieldMemberships)
			items[0], items[1] = items[1], items[0]
		}, true, CodePayloadParse},
		{"unsorted attributes", func(d *delivery) {
			scalars := d.item(fieldMetrics, 0)["scalarInputs"].([]any)
			scalars[0], scalars[len(scalars)-1] = scalars[len(scalars)-1], scalars[0]
		}, true, CodePayloadParse},

		{"counts unlike the descriptor", func(d *delivery) {
			d.descriptor.Counts = map[string]any{"metricCount": json.Number("3")}
		}, false, CodeCount},
		{"result hash unlike the descriptor", func(d *delivery) { d.descriptor.ResultHash = other }, false, CodeResultHash},
		{"attempt unlike the descriptor", func(d *delivery) { d.root["attemptToken"] = "attempt-0" }, false, CodeResultHash},

		{"metric hash", func(d *delivery) { d.item(fieldMetrics, 1)["metricHash"] = other }, false, CodeSectionHash},
		{"changed metric value", func(d *delivery) {
			d.item(fieldMetrics, 1)["requiredCapabilities"] = []any{"OTHER"}
		}, false, CodeSectionHash},

		{"lost item", func(d *delivery) { d.root[fieldObservations] = d.items(fieldObservations)[1:] }, false, CodeCount},
		{"two metrics", func(d *delivery) { d.root[fieldMetrics] = d.items(fieldMetrics)[:2] }, true, CodeCount},
		{"a finding", func(d *delivery) { d.root[fieldFindings] = []any{map[string]any{"findingId": "f"}} }, false, CodeCount},
		{"population", func(d *delivery) { d.item(fieldMetrics, 0)["populationCount"] = json.Number("999") }, true, CodeCount},

		{"unknown review unit", func(d *delivery) { delete(d.references.Units, d.unit()) }, false, CodeEvidenceReference},
		{"unknown evidence", func(d *delivery) { clear(d.references.Evidence) }, false, CodeEvidenceReference},
		{"unknown record", func(d *delivery) { clear(d.references.Records) }, false, CodeEvidenceReference},
		{"dangling membership", func(d *delivery) {
			d.root[fieldMemberships] = d.items(fieldMemberships)[1:]
		}, true, CodeEvidenceReference},
		{"dangling relation", func(d *delivery) { d.root[fieldRelations] = []any{} }, true, CodeEvidenceReference},
		{"repeated item", func(d *delivery) {
			items := d.items(fieldOutcomes)
			d.root[fieldOutcomes] = append([]any{items[0]}, items...)
		}, true, CodeResultItemDuplicate},

		{"section hash", func(d *delivery) {
			d.item(fieldOutcomes, 0)["settlementCurrency"] = "XXX"
		}, false, CodeSectionHash},
		{"manifest", func(d *delivery) {
			manifest := map[string]any{}
			for name, value := range d.root["resultDigestManifest"].(map[string]any) {
				manifest[name] = value
			}
			manifest["inputHash"] = other
			d.root["resultDigestManifest"] = manifest
		}, false, CodeResultHash},
		{"result hash", func(d *delivery) {
			d.root["resultHash"], d.descriptor.ResultHash = other, other
		}, false, CodeResultHash},

		// The code is the one of the first step, wherever the later fault stands in the document.
		{"shape before reference", func(d *delivery) {
			clear(d.references.Records)
			d.item(fieldOutcomes, 4)["outcome"] = "DRAW"
		}, false, CodeSchema},
		{"count before reference", func(d *delivery) {
			clear(d.references.Records)
			d.root[fieldObservations] = d.items(fieldObservations)[1:]
		}, false, CodeCount},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := delivered(t)
			tc.change(d)
			if tc.sealed {
				d.reseal(t)
			}
			if _, err := d.verify(t, d.bytes(t)); RejectionCode(err) != tc.want {
				t.Fatalf("%v, want %s", err, tc.want)
			}
		})
	}
}

// Every membership lists the whole evidence of its unit (ADR-108). Each case changes one list of the last one, so
// the memberships before it, whatever unit they are of, do not speak for it.
func TestVerifyRequiresTheWholeEvidenceOfAUnit(t *testing.T) {
	for _, list := range []string{"allocationRecordIds", "canonicalRecordIds", "sourceEvidenceSnapshotIds"} {
		for name, change := range map[string]func(ids, others []any) []any{
			"unchanged":            func(ids, _ []any) []any { return ids },
			"one left out":         func(ids, _ []any) []any { return ids[1:] },
			"none":                 func([]any, []any) []any { return []any{} },
			"one more of another":  func(ids, others []any) []any { return append(others[:1:1], ids...) },
			"those of another":     func(_, others []any) []any { return others },
			"one replaced by that": func(ids, others []any) []any { return append(others[:1:1], ids[1:]...) },
		} {
			t.Run(list+" "+name, func(t *testing.T) {
				d := delivered(t)
				count := len(d.items(fieldMemberships))
				// baseline-1 sorts before the unit of the last membership.
				last, first := d.item(fieldMemberships, count-1), map[string]any{}
				for i := range count {
					if d.item(fieldMemberships, i)["reviewUnitId"] == "baseline-1" {
						first = d.item(fieldMemberships, i)
					}
				}
				if last["reviewUnitId"] == "baseline-1" || first["reviewUnitId"] == nil {
					t.Fatal("the vector has other memberships")
				}
				last[list] = change(last[list].([]any), first[list].([]any))
				d.reseal(t)

				want := CodeEvidenceReference
				if name == "unchanged" {
					want = ""
				}
				if _, err := d.verify(t, d.bytes(t)); RejectionCode(err) != want {
					t.Fatalf("%v, want %q", err, want)
				}
			})
		}
	}
}

// pair is the first loss and entry pair of the vector.
func (d *delivery) pair() map[string]any { return d.exposure()["pairs"].([]any)[0].(map[string]any) }

// group is the only baseline group of the vector: five episodes, of which its two pairs take three and five.
func (d *delivery) group() map[string]any {
	return d.exposure()["baselineGroups"].([]any)[0].(map[string]any)
}

func (d *delivery) exposure() map[string]any {
	for i := range d.items(fieldMetrics) {
		if values := d.item(fieldMetrics, i)["values"].(map[string]any); values["pairs"] != nil {
			return values
		}
	}
	panic("the vector has no pairs")
}

func (d *delivery) unit() string { return d.item(fieldOutcomes, 0)["reviewUnitId"].(string) }

func TestResealedVectorIsStillAccepted(t *testing.T) {
	d := delivered(t)
	d.reseal(t)
	if d.root["resultHash"] != vectorResultHash {
		t.Fatal("the test builds hashes unlike the contract")
	}
	if _, err := d.verify(t, d.bytes(t)); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyRefusesDocumentsThatAreNotStrictJSON(t *testing.T) {
	d := delivered(t)
	payload := string(d.bytes(t))
	for name, raw := range map[string]string{
		"empty":                 "",
		"truncated":             payload[:len(payload)/2],
		"trailing value":        payload + "{}",
		"duplicate name":        `{"status":"COMPLETED",` + payload[1:],
		"unsafe integer":        strings.Replace(payload, `"deletionGeneration":0`, `"deletionGeneration":9007199254740992`, 1),
		"fraction":              strings.Replace(payload, `"deletionGeneration":0`, `"deletionGeneration":0.0`, 1),
		"invalid UTF-8":         strings.Replace(payload, `"job-1"`, "\"job-\xff\"", 1),
		"duplicate nested name": strings.Replace(payload, `"counts":{`, `"counts":{"metricCount":3,`, 1),
	} {
		if raw == payload {
			t.Fatal(name, "changed nothing")
		}
		if _, err := d.verify(t, []byte(raw)); RejectionCode(err) != CodePayloadParse {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := d.verify(t, []byte("[]")); RejectionCode(err) != CodeSchema {
		t.Errorf("array: %v", err)
	}
}

func TestVerifyDoesNotJudgeAPayloadItCouldNotRead(t *testing.T) {
	d := delivered(t)
	payload, broken := d.bytes(t), errors.New("disk")
	from := io.MultiReader(bytes.NewReader(payload[:len(payload)/2]), iotest.ErrReader(broken))
	_, err := Verify(t.Context(), from, d.expected, d.descriptor, d.references)
	if !errors.Is(err, broken) || RejectionCode(err) != "" {
		t.Fatal(err)
	}
}

// Order is the one of UTF-16 code units, where a supplementary character comes before U+FF5E.
func TestSortKeyOrdersLikeUTF16(t *testing.T) {
	ids := []string{"a", "ab", "b", "é", "가", "\U0001F600", "～"}
	for i := 1; i < len(ids); i++ {
		if bytes.Compare(SortKey(ids[i-1]), SortKey(ids[i])) >= 0 || canonicaljson.CompareUTF16(ids[i-1], ids[i]) >= 0 {
			t.Errorf("%q does not come before %q", ids[i-1], ids[i])
		}
	}
}
