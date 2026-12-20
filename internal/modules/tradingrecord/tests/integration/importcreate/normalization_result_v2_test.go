package importcreate_test

import (
	"context"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	client "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/compute/normalization"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/workspace"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/normalization"
	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

const (
	vectorV2Path = "../../../internal/domain/normalization/testdata/result-integrity-v2.json"
	// The instrument of the oracle's records, pinned on the Run with its settlement asset.
	vectorTerms = `[{"instrumentId":"instrument-synthetic-1","settlementAsset":"USDT"}]`
)

// v2Queue claims the V1 dispatch of the rig and hands it over as a V2 Run. Admission and both claims still only
// take V1, so no stored Run can reach the V2 path on its own. The Run's stored input has to be as admitted while
// a claim reads it, so before restores it and claimed changes it again.
type v2Queue struct {
	persistence.ResultQueue
	before, claimed func(context.Context) error
}

func (q v2Queue) ClaimResultReady(ctx context.Context, owner string, now, until time.Time) (
	persistence.ClaimedResult, bool, error,
) {
	if err := q.before(ctx); err != nil {
		return persistence.ClaimedResult{}, false, err
	}
	claim, found, err := q.ResultQueue.ClaimResultReady(ctx, owner, now, until)
	claim.DispatchPin, claim.RunPin = domain.ResultPinV2, domain.ResultPinV2
	if err == nil && found {
		err = q.claimed(ctx)
	}
	return claim, found, err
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

// newResultV2Rig serves the V2 oracle bound to the submitted job to a receiver of a V2 Run.
func newResultV2Rig(t *testing.T, edit func(object)) resultRig {
	t.Helper()
	r := newResultRig(t)
	create := r.compute.requests()[0]
	jobID := r.current(t).job
	decoded, err := domain.DecodeStored(string(loadVectorV2(t).Payload))
	if err != nil {
		t.Fatal(err)
	}
	document := decoded.(object)
	if edit != nil {
		edit(document)
	}
	r.results.document = rebind(t, document, create, jobID, r.jobs.job(jobID).token)
	r.results.payload = encode(t, r.results.document)
	r.receive = newReceiverV2(t, r, vectorTerms)
	return r
}

// newReceiverV2 assembles the receiver from its real adapters; only the claimed pair differs, and the Run takes
// the given instrument terms once it is claimed.
func newReceiverV2(t *testing.T, r resultRig, terms string) func(context.Context) (bool, error) {
	t.Helper()
	roots := x509.NewCertPool()
	roots.AddCert(r.server.Certificate())
	compute, err := client.New(client.Options{Origin: r.server.URL, RootCAs: roots, Timeout: 5 * time.Second,
		Credential: func(context.Context) (string, error) { return "test-internal-key", nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(compute.Close)
	root := t.TempDir()
	for _, name := range []string{"control", "data"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	spools, err := workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(spools.Close)

	var admitted string
	if err := r.pool.QueryRow(r.ctx, `SELECT instrument_terms_json::text FROM trading_normalization_runs`).
		Scan(&admitted); err != nil {
		t.Fatal(err)
	}
	pin := func(value string) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := r.pool.Exec(ctx, `UPDATE trading_normalization_runs SET instrument_terms_json=$1::jsonb`, value)
			return err
		}
	}
	results := store.NewResults(r.pool)
	receiver, err := service.NewReceiver(service.ReceiverDependencies{
		Queue:  v2Queue{results, pin(admitted), pin(terms)},
		Stages: results, Compute: compute, Spools: spools, Lease: 5 * time.Minute,
		Record: func(ctx context.Context, fn func(context.Context, persistence.ResultStore) error) error {
			return r.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
				return fn(ctx, store.NewResultStore(r.pool, scope))
			})
		},
		Now: time.Now, Jitter: func() float64 { return 0 },
		NewID: func() (string, error) {
			var b [16]byte
			if _, err := rand.Read(b[:]); err != nil {
				return "", err
			}
			b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
			return uuidText(b), nil
		},
	})
	if err != nil {
		t.Fatal(errors.Join(errors.New("assemble the V2 receiver"), err))
	}
	return receiver.Execute
}

func uuidText(b [16]byte) string {
	const hexadecimal = "0123456789abcdef"
	out := make([]byte, 0, 36)
	for i, value := range b {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			out = append(out, '-')
		}
		out = append(out, hexadecimal[value>>4], hexadecimal[value&0x0f])
	}
	return string(out)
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
	declare(d, domain.CanonicalRecords, "7")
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
FROM trading_normalization_staged_items`, domain.AnalyticsInputSupplement, domain.AnalyticsInputSupplementRows).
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
	const invalid, schema = domain.EvidenceInvalid, domain.SchemaUnsupported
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
		"identical row twice":  {func(d object) { appendRow(d, "unit-synthetic-1") }, domain.ItemConflict},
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
			declare(d, domain.ReviewUnits, "2")
			d["counts"].(object)["reviewUnitCount"] = json.Number("2")
		}, domain.ItemConflict},
		"unexplained summary": {addSummary, invalid},
		// A match that names the summary and the unit passes the references; the added record then shows in the counts.
		"explained summary": {func(d object) {
			addSummary(d)
			d["reconciliationManifest"].(object)["reconciliationMatches"] = []any{object{"matchId": "match-1",
				"summaryRecordId": "record-summary-1", "reviewUnitId": "unit-synthetic-1",
				"candidateReviewUnitIds": []any{}, "evidenceRecordIds": []any{}, "deltas": []any{}}}
			declare(d, domain.ReconciliationMatches, "1")
		}, domain.CountMismatch},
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
	r.receive = newReceiverV2(t, r, strings.Replace(vectorTerms, `"USDT"`, `"BUSD"`, 1))
	r.mustReceive(t, true)
	r.mustFail(t, domain.EvidenceInvalid)
}

// A complete payload of the other pair is a mismatch in both directions, and V1 takes no supplement.
func TestResultPayloadOfTheOtherPair(t *testing.T) {
	pinned := func(pin domain.ResultPin) func(object) {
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
			pinned(domain.ResultPinV1)(d)
			d["sectionDigests"] = slices.DeleteFunc(slices.Clone(d["sectionDigests"].([]any)), func(digest any) bool {
				return digest.(object)["sectionType"] == domain.AnalyticsInputSupplement
			})
		}
		r.mustReceive(t, true)
		r.mustFail(t, domain.PinMismatch)
	})
	t.Run("V1 payload on a V2 Run", func(t *testing.T) {
		r := newResultRig(t)
		r.results.describe = pinned(domain.ResultPinV2)
		r.receive = newReceiverV2(t, r, vectorTerms)
		r.mustReceive(t, true)
		r.mustFail(t, domain.PinMismatch)
	})
	t.Run("V1 payload with a supplement", func(t *testing.T) {
		r := newResultRig(t)
		r.results.document["analyticsInputSupplement"] = newResultV2Document(t, r)["analyticsInputSupplement"]
		r.results.payload = encode(t, r.results.document)
		r.mustReceive(t, true)
		r.mustFail(t, domain.SchemaUnsupported)
	})
}

// newResultV2Document binds the V2 oracle to the job of a rig without changing what the rig serves.
func newResultV2Document(t *testing.T, r resultRig) object {
	t.Helper()
	decoded, err := domain.DecodeStored(string(loadVectorV2(t).Payload))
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
