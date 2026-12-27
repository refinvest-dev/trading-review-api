package importcreate_test

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/testsupport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// Local sizing measurement of V1 and V2 results (NV2-A16). The payloads are written by Compute's serializer from
// synthetic trades; nothing here asserts a timing. It is skipped unless it is asked for:
//
//	TRADING_REVIEW_MEASURE_NORMALIZATION_SIZE=1
//	TRADING_REVIEW_COMPUTE_DIR=<Compute checkout with its .venv>     (read only, python -B)
//	TRADING_REVIEW_MEASURE_SHAPES=1x1000,100x10                      (review units x allocations per unit)
//	TRADING_REVIEW_MEASURE_SHAPES=1000x2@600:alternate               (units 600 seconds apart, half or "all" lose)
//	TRADING_REVIEW_MEASURE_ROUNDS=3                                  (publication measurement only)
//	TRADING_REVIEW_MEASURE_VERSIONS=v1                               (publication measurement only)
//	TRADING_REVIEW_MEASURE_LEASE=10s                                 (lease measurement)
//	TRADING_REVIEW_MEASURE_STAGE_BUDGET=90s                          (measurement on a kept stage)
//	TRADING_REVIEW_MEASURE_CHECK=supplement.threeRecords             (kept stage: one check only)
//	TRADING_REVIEW_MEASURE_NESTLOOP=off                              (the receiver plans without nested loops)
//	TRADING_REVIEW_TEST_DATABASE_URL=<loopback refinvest_integration> (publication and limit measurements)
const (
	sizedInstrument = "BINANCE:USDS_FUTURES:SYNTHUSDT"
	// The production defaults of the result job.
	sizedResultLease    = 15 * time.Minute
	sizedRequestTimeout = 20 * time.Second
)

// The indexes Core V5, V7 and V23 add, which decide the plans of the checks and which the fixture schema omits.
const sizedCoreIndexes = `
CREATE INDEX trading_normalization_staged_section_idx ON trading_normalization_staged_items(run_id, section_type);
CREATE INDEX trading_normalization_staged_order_idx
    ON trading_normalization_staged_items(run_id, section_type, item_sort_key COLLATE "C");
CREATE INDEX trading_ledger_revision_records_record_row_idx
    ON trading_ledger_revision_records(trading_book_id, record_id, source_evidence_snapshot_id);`

type sizedShape struct {
	units, allocations int
	// spacing is "<seconds>:<losses>" of the generator, or empty for units that follow each other and win.
	spacing string
}

func (s sizedShape) String() string {
	text := strconv.Itoa(s.units) + "x" + strconv.Itoa(s.allocations)
	if s.spacing != "" {
		text += "@" + s.spacing
	}

	return text
}

func sizedShapes(t *testing.T) []sizedShape {
	t.Helper()
	if os.Getenv("TRADING_REVIEW_MEASURE_NORMALIZATION_SIZE") != "1" {
		t.Skip("set TRADING_REVIEW_MEASURE_NORMALIZATION_SIZE=1 for the local sizing measurement")
	}
	text := os.Getenv("TRADING_REVIEW_MEASURE_SHAPES")
	if text == "" {
		text = "1x1000,100x10"
	}
	var shapes []sizedShape
	for _, part := range strings.Split(text, ",") {
		counts, spacing, _ := strings.Cut(strings.TrimSpace(part), "@")
		units, allocations, ok := strings.Cut(counts, "x")
		u, errUnits := strconv.Atoi(units)
		a, errAllocations := strconv.Atoi(allocations)
		if !ok || errUnits != nil || errAllocations != nil {
			t.Fatal("TRADING_REVIEW_MEASURE_SHAPES takes <units>x<allocations>, got", part)
		}
		shapes = append(shapes, sizedShape{units: u, allocations: a, spacing: spacing})
	}
	return shapes
}

// sizedPlanner names the planner setting of the measured receiver.
func sizedPlanner() string {
	if os.Getenv("TRADING_REVIEW_MEASURE_NESTLOOP") == "off" {
		return "nestloop-off"
	}
	return "default"
}

var sizedPins = []struct {
	name string
	pin  normalizationrun.ResultPin
}{{"v1", normalizationrun.ResultPinV1}, {"v2", normalizationrun.ResultPinV2}}

// generateSized runs the generator once and returns the directory that holds v1.json and v2.json.
func generateSized(t *testing.T, shape sizedShape) string {
	t.Helper()
	compute := os.Getenv("TRADING_REVIEW_COMPUTE_DIR")
	if compute == "" {
		t.Fatal("set TRADING_REVIEW_COMPUTE_DIR to a Compute checkout")
	}
	python := filepath.Join(compute, ".venv", "bin", "python")
	if runtime.GOOS == "windows" {
		python = filepath.Join(compute, ".venv", "Scripts", "python.exe")
	}
	script, err := filepath.Abs(filepath.Join("testdata", "generate_sized_import.py"))
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	arguments := []string{"-B", script, strconv.Itoa(shape.units), strconv.Itoa(shape.allocations), out}
	if seconds, losses, ok := strings.Cut(shape.spacing, ":"); ok {
		arguments = append(arguments, seconds, losses)
	}
	command := exec.Command(python, arguments...)
	command.Dir = compute
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	started := time.Now()
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("generator: %v\n%s", err, output)
	}
	t.Logf("generated %v in %v: %s", shape, time.Since(started).Round(time.Millisecond), bytes.TrimSpace(output))
	return out
}

func readSized(t *testing.T, dir, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// itemCost counts a value the way the item limits of the result reader do: every name and value is its text plus
// one.
func itemCost(value any) int {
	switch v := value.(type) {
	case map[string]any:
		cost := 0
		for name, member := range v {
			cost += len(name) + 1 + itemCost(member)
		}
		return cost
	case []any:
		cost := 0
		for _, member := range v {
			cost += itemCost(member)
		}
		return cost
	case string:
		return len(v) + 1
	case json.Number:
		return len(v) + 1
	case bool:
		return 6
	}
	return 5
}

func jsonTokens(t *testing.T, payload []byte) int {
	t.Helper()
	decoder := jsontext.NewDecoder(bytes.NewReader(payload))
	for count := 0; ; count++ {
		if _, err := decoder.ReadToken(); errors.Is(err, io.EOF) {
			return count
		} else if err != nil {
			t.Fatal(err)
		}
	}
}

// TestNormalizationResultSizeParser measures the payload against the limits of the reader. It needs no database.
func TestNormalizationResultSizeParser(t *testing.T) {
	for _, shape := range sizedShapes(t) {
		dir := generateSized(t, shape)
		for _, version := range sizedPins {
			payload := readSized(t, dir, version.name)
			decoded, err := canonicaljson.Decode(string(payload))
			if err != nil {
				t.Fatal(err)
			}
			document := decoded.(object)
			unit, row := 0, 0
			for _, item := range document["reconciliationManifest"].(object)["reviewUnits"].([]any) {
				unit = max(unit, itemCost(item))
			}
			if supplement, ok := document["analyticsInputSupplement"].(object); ok {
				for _, item := range supplement["reviewUnitEngineInputs"].([]any) {
					row = max(row, itemCost(item))
				}
			}

			started := time.Now()
			_, err = testsupport.ReadResult(bytes.NewReader(payload), version.pin, func(string, any) error { return nil })
			parse := time.Since(started)
			code, _ := testsupport.ResultCode(err)
			started = time.Now()
			_, _ = testsupport.ReadResult(bytes.NewReader(payload), version.pin, func(section string, value any) error {
				_, err := testsupport.NewStagedItem(section, value)
				return err
			})
			staged := time.Since(started)

			t.Logf("PARSER shape=%v version=%s bytes=%d tokens=%d maxUnitCost=%d maxRowCost=%d reader=%q "+
				"parse=%v parseAndCanonical=%v", shape, version.name, len(payload), jsonTokens(t, payload), unit, row,
				code, parse.Round(time.Millisecond), staged.Round(time.Millisecond))
		}
	}
}

// storeSized rewrites the admitted Run, before anything is sent, into a Run of the generated instrument and pair.
func storeSized(pin normalizationrun.ResultPin) func(*testing.T, dispatchRig) {
	return func(t *testing.T, r dispatchRig) {
		t.Helper()
		r.exec(t, `UPDATE trading_normalization_runs SET
  instrument_terms_json=replace(instrument_terms_json::text,'instrument-example','`+sizedInstrument+`')::jsonb,
  input_identity_json=replace(input_identity_json::text,'instrument-example','`+sizedInstrument+`')::jsonb,
  target_version_set_json=replace(target_version_set_json::text,'instrument-example','`+sizedInstrument+`')::jsonb`)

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
}

type tracedQuery struct {
	sql        string
	args       []any
	connection uint32
	start, end time.Time
	err        error
}

func (q tracedQuery) took() time.Duration { return q.end.Sub(q.start) }

// queryTrace records every statement of the measured receiver, including begin and commit.
type queryTrace struct {
	mu      sync.Mutex
	queries []tracedQuery
}

type queryTraceKey struct{}

func (q *queryTrace) TraceQueryStart(ctx context.Context, connection *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, queryTraceKey{}, tracedQuery{sql: strings.TrimSpace(data.SQL), args: data.Args,
		connection: connection.PgConn().PID(), start: time.Now()})
}

func (q *queryTrace) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	query, ok := ctx.Value(queryTraceKey{}).(tracedQuery)
	if !ok {
		return
	}
	query.end, query.err = time.Now(), data.Err
	q.mu.Lock()
	defer q.mu.Unlock()
	q.queries = append(q.queries, query)
}

func (q *queryTrace) all() []tracedQuery {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]tracedQuery(nil), q.queries...)
}

type sizedRig struct {
	resultRig
	trace   *queryTrace
	measure func(context.Context) (bool, error)
	// lease is the claim of the result job and the deadline the Worker gives one run of it.
	lease time.Duration
}

// newSizedRig serves one generated payload, bound to the submitted job, to a receiver whose statements are traced.
// after changes the admitted Run once more, before anything is sent.
func newSizedRig(t *testing.T, pin normalizationrun.ResultPin, payload []byte, lease, requestTimeout time.Duration,
	after ...func(*testing.T, dispatchRig),
) sizedRig {
	t.Helper()
	decoded, err := canonicaljson.Decode(string(payload))
	if err != nil {
		t.Fatal(err)
	}
	prepare := append([]func(*testing.T, dispatchRig){storeSized(pin)}, after...)
	r := sizedRig{resultRig: newResultRig(t, prepare...), trace: &queryTrace{}, lease: lease}
	// The fixture context ends after 45 seconds, which a large publication can pass.
	long, cancel := context.WithTimeout(context.Background(), time.Hour)
	t.Cleanup(cancel)
	r.ctx = long
	r.ddl(t, sizedCoreIndexes)

	jobID := r.current(t).job
	bound := rebind(t, decoded.(object), r.compute.requests()[0], jobID, r.jobs.job(jobID).token)
	served, err := canonicaljson.Marshal(bound)
	if err != nil {
		t.Fatal(err)
	}
	r.results.document, r.results.payload = bound, served

	config := r.pool.Config()
	config.ConnConfig.Tracer = r.trace
	// A check that grows with the square of the input has to end the measurement, not hang it.
	config.ConnConfig.RuntimeParams["statement_timeout"] = "600000"
	if sizedPlanner() == "nestloop-off" {
		config.ConnConfig.RuntimeParams["enable_nestloop"] = "off"
	}
	pool, err := pgxpool.NewWithConfig(r.ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	runner, err := database.NewRunner(pool, database.Options{CleanupTimeout: 3 * time.Second,
		ObserveCleanup: func(err error) { t.Log("cleanup:", err) }})
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(r.server.Certificate())
	receive, closeReceive, err := normalization.NewReceiver(pool, runner, normalization.ResultOptions{
		ComputeOrigin: r.server.URL, ComputeRootCAs: roots,
		Credential:     func(context.Context) (string, error) { return "test-internal-key", nil },
		RequestTimeout: requestTimeout, Lease: lease, WorkspaceRoot: r.workspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeReceive)
	r.measure = receive
	return r
}

// tick runs one claim under the deadline the Worker gives the result job.
func (r sizedRig) tick(t *testing.T) (time.Duration, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(r.ctx, r.lease)
	defer cancel()
	started := time.Now()
	handled, err := r.measure(ctx)
	took := time.Since(started)
	if err == nil && !handled {
		t.Fatal("nothing was claimed")
	}
	return took, err
}

// The statements of the reference checks, told apart by a text only one of them has.
var sizedChecks = []struct{ name, text string }{
	{"evidence.snapshotRole", "->> (e.item_json->>'artifactRole')"},
	{"evidence.recordSnapshot", "(item_json->>'recordHash') !~"},
	{"evidence.allocationRecord", "a.value->>'reviewUnitId' IS DISTINCT FROM"},
	{"evidence.duplicateAllocation", "HAVING count(*)>1) duplicate"},
	{"evidence.matches", "m.section_type='RECONCILIATION_MATCHES'"},
	{"evidence.issues", "i.section_type='RECONCILIATION_ISSUES'"},
	{"supplement.duplicateAllocation", "GROUP BY e.extra->>'allocationId'"},
	{"supplement.unitsOneToOne", "'STABLE_EPISODE_TIME'"},
	{"supplement.unitEvidence", "jsonb_build_object('instrumentId'"},
	{"supplement.outsideAllocations", ") unallocated"},
	{"supplement.summaryExplained", ") unexplained"},
	{"supplement.allocationsOneToOne", "p.public->'allocatedFee'<>'null'"},
	{"supplement.threeRecords", "ARRAY['EXECUTION','FEE','VENUE_REPORTED_PNL']"},
	{"supplement.currencies", "t.value->>'settlementAsset'"},
}

// The statements of the publication Tx.
var sizedWrites = []struct{ name, text string }{
	{"insert.revision", "INSERT INTO trading_ledger_revisions"},
	{"insert.evidence", "INSERT INTO trading_source_evidence_snapshots"},
	{"compare.evidence", "e.evidence_json<>i.item_json"},
	{"insert.records", "INSERT INTO trading_records"},
	{"compare.records", "r.record_json<>i.item_json"},
	{"insert.membership", "INSERT INTO trading_ledger_revision_records"},
	{"insert.reviewUnits", "INSERT INTO trading_ledger_review_units"},
	{"insert.allocations", "INSERT INTO trading_ledger_allocations"},
	{"insert.supplement", "INSERT INTO trading_ledger_analytics_supplement"},
	{"count.supplement", "FROM trading_ledger_analytics_supplement WHERE revision_id"},
	{"delete.staging", "DELETE FROM trading_normalization_result_staging"},
}

type phases struct {
	tick, stage, verify, publish, bookLock time.Duration
	// verifyOnly is the time from the complete stage to the last check, also when publication is held.
	verifyOnly time.Duration
	// pages is the time of the paged reads of the stage, which verification repeats per section.
	pages          time.Duration
	checks, writes map[string]time.Duration
	failed         []string
}

func readPhases(tick time.Duration, queries []tracedQuery) phases {
	p := phases{tick: tick, checks: map[string]time.Duration{}, writes: map[string]time.Duration{}}
	var stageStart, stageEnd, lockedAt time.Time
	var publisher uint32
	baseSaved := false
	begun := map[uint32]time.Time{}
	for _, q := range queries {
		if q.err != nil {
			p.failed = append(p.failed, strings.SplitN(q.sql, "\n", 2)[0]+": "+q.err.Error())
		}
		lower := strings.ToLower(q.sql)
		switch {
		case strings.HasPrefix(lower, "begin"):
			begun[q.connection] = q.start
		case strings.HasPrefix(lower, "commit"):
			if baseSaved && stageEnd.IsZero() {
				stageEnd = q.end
			}
			if q.connection == publisher && p.publish == 0 {
				p.publish = q.end.Sub(begun[publisher])
				p.bookLock = q.end.Sub(lockedAt)
				p.verify = begun[publisher].Sub(stageEnd)
			}
		case strings.Contains(q.sql, "INSERT INTO trading_normalization_result_staging"):
			stageStart = q.start
		case strings.Contains(q.sql, "SET base_json="):
			baseSaved = true
		case strings.Contains(q.sql, "FROM trading_books WHERE id=$1") && strings.HasSuffix(q.sql, "FOR UPDATE"):
			lockedAt, publisher = q.end, q.connection
		}
		if strings.Contains(q.sql, `item_sort_key COLLATE "C">$3`) {
			p.pages += q.took()
		}
		for _, check := range sizedChecks {
			if strings.Contains(q.sql, check.text) {
				p.checks[check.name] += q.took()
				p.verifyOnly = q.end.Sub(stageEnd)
			}
		}
		if q.connection != publisher {
			continue
		}
		for _, write := range sizedWrites {
			if strings.Contains(q.sql, write.text) {
				p.writes[write.name] += q.took()
				break
			}
		}
	}
	if !stageEnd.IsZero() {
		p.stage = stageEnd.Sub(stageStart)
	}
	return p
}

func milliseconds(values map[string]time.Duration) string {
	out := map[string]int64{}
	for name, took := range values {
		out[name] = took.Milliseconds()
	}
	raw, _ := json.Marshal(out)
	return string(raw)
}

// TestNormalizationResultSizePublication measures one claim from download to ACK outbox for both pairs.
func TestNormalizationResultSizePublication(t *testing.T) {
	shapes := sizedShapes(t)
	rounds, err := strconv.Atoi(os.Getenv("TRADING_REVIEW_MEASURE_ROUNDS"))
	if err != nil || rounds < 1 {
		rounds = 1
	}
	for _, shape := range shapes {
		dir := generateSized(t, shape)
		for round := 1; round <= rounds; round++ {
			for _, version := range sizedPins {
				if only := os.Getenv("TRADING_REVIEW_MEASURE_VERSIONS"); only != "" && only != version.name {
					continue
				}
				t.Run(shape.String()+"/"+version.name+"/"+strconv.Itoa(round), func(t *testing.T) {
					r := newSizedRig(t, version.pin, readSized(t, dir, version.name), sizedResultLease, sizedRequestTimeout)
					took, err := r.tick(t)
					got := r.received(t)
					p := readPhases(took, r.trace.all())
					t.Logf("PUBLICATION planner=%s shape=%v version=%s round=%d bytes=%d dispatch=%s session=%s last=%q failure=%q "+
						"err=%v tickMs=%d stageMs=%d verifyMs=%d pageReadMs=%d publishTxMs=%d bookLockMs=%d", sizedPlanner(), shape, version.name, round,
						len(r.results.payload), got.dispatch, got.session, got.last, got.failure, err,
						p.tick.Milliseconds(), p.stage.Milliseconds(), p.verify.Milliseconds(), p.pages.Milliseconds(),
						p.publish.Milliseconds(),
						p.bookLock.Milliseconds())
					t.Logf("CHECKS shape=%v version=%s ms=%s", shape, version.name, milliseconds(p.checks))
					t.Logf("WRITES shape=%v version=%s ms=%s", shape, version.name, milliseconds(p.writes))
					for _, failed := range p.failed {
						t.Log("FAILED", failed)
					}
					if got.dispatch != "PUBLISHED" {
						return
					}
					supplement := 0
					if version.pin == normalizationrun.ResultPinV2 {
						supplement = shape.units
					}
					if units, rows, allocations := r.count(t, `SELECT count(*) FROM trading_ledger_review_units`),
						r.count(t, `SELECT count(*) FROM trading_ledger_analytics_supplement`),
						r.count(t, `SELECT count(*) FROM trading_ledger_allocations`); units != shape.units ||
						rows != supplement || allocations != shape.units*shape.allocations {
						t.Fatal("published rows differ", units, rows, allocations)
					}
				})
			}
		}
	}
}

// TestNormalizationResultSizeBeyondLimit records what happens today to a result the reader has no room for: every
// claim of the Run until it ends. The waits between claims are skipped.
func TestNormalizationResultSizeBeyondLimit(t *testing.T) {
	shapes := sizedShapes(t)
	for _, shape := range shapes {
		dir := generateSized(t, shape)
		for _, version := range sizedPins {
			t.Run(shape.String()+"/"+version.name, func(t *testing.T) {
				r := newSizedRig(t, version.pin, readSized(t, dir, version.name), sizedResultLease, sizedRequestTimeout)
				for attempt := 1; attempt <= 50; attempt++ {
					took, err := r.tick(t)
					got := r.received(t)
					t.Logf("LIMIT shape=%v version=%s bytes=%d attempt=%d tickMs=%d dispatch=%s session=%s last=%q "+
						"failure=%q lookups=%d fetches=%d stagedItems=%d err=%v", shape, version.name,
						len(r.results.payload), attempt, took.Milliseconds(), got.dispatch, got.session, got.last,
						got.failure, r.results.lookups, r.results.fetches, got.items, err)
					if got.dispatch != "RESULT_READY" {
						var retryable bool
						var action string
						if got.session == "PROCESSING_FAILED" {
							if err := r.pool.QueryRow(r.ctx, `SELECT failure_retryable,failure_user_action
FROM trading_import_sessions`).Scan(&retryable, &action); err != nil {
								t.Fatal(err)
							}
						}
						t.Logf("LIMIT-END shape=%v version=%s retryable=%v userAction=%q retryPolicy=%s", shape,
							version.name, retryable, action, r.text(t, `SELECT retry_policy_json::text FROM trading_normalization_runs`))
						return
					}
					r.due(t)
				}
				t.Fatal("the Run did not end")
			})
		}
	}
}

// TestNormalizationResultSizePlans keeps the verified stage with the transition pause and runs every slow check
// again with its plan, first as publication sees the rows and then with planner statistics for them.
func TestNormalizationResultSizePlans(t *testing.T) {
	shapes := sizedShapes(t)
	for _, shape := range shapes {
		dir := generateSized(t, shape)
		for _, version := range sizedPins {
			t.Run(shape.String()+"/"+version.name, func(t *testing.T) {
				r := newSizedRig(t, version.pin, readSized(t, dir, version.name), sizedResultLease, sizedRequestTimeout)
				// The rows stay without statistics, so both runs of a check are planned from a known state.
				r.ddl(t, `ALTER TABLE trading_normalization_staged_items SET (autovacuum_enabled=false)`)
				r.pause(t, true)
				if _, err := r.tick(t); err != nil {
					t.Fatal(err)
				}
				if got := r.received(t); got.staging != "VALIDATED" {
					t.Fatalf("%+v %v", got, readPhases(0, r.trace.all()).failed)
				}
				queries := r.trace.all()
				t.Logf("VERIFY shape=%v version=%s ms=%d", shape, version.name, readPhases(0, queries).verifyOnly.Milliseconds())
				variants := os.Getenv("TRADING_REVIEW_MEASURE_VARIANTS")
				if variants == "" {
					variants = "current,analyzed"
				}
				for _, variant := range strings.Split(variants, ",") {
					if variant != "current" && variant != "analyzed" {
						continue
					}
					if variant == "analyzed" {
						r.ddl(t, `ANALYZE trading_normalization_staged_items`)
					}
					for _, check := range sizedChecks {
						for _, q := range queries {
							if strings.Contains(q.sql, check.text) {
								r.explain(t, shape, version.name, check.name, variant, q)
								break
							}
						}
					}
				}
			})
		}
	}
}

// explain reports one check with its execution time and, when it is slow, its plan.
func (r sizedRig) explain(t *testing.T, shape sizedShape, version, name, variant string, q tracedQuery) {
	t.Helper()
	started := time.Now()
	rows, err := r.pool.Query(r.ctx, `EXPLAIN (ANALYZE, TIMING OFF) `+q.sql, q.args...)
	if err != nil {
		t.Fatal(name, err)
	}
	var plan []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(name, err)
		}
		plan = append(plan, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(name, err)
	}
	took := time.Since(started)
	t.Logf("PLAN shape=%v version=%s check=%s variant=%s ms=%d", shape, version, name, variant, took.Milliseconds())
	if took > 200*time.Millisecond && os.Getenv("TRADING_REVIEW_MEASURE_PLAN_TEXT") == "1" {
		t.Log("\n" + strings.Join(plan, "\n"))
	}
}

// TestNormalizationResultSizeBeyondLease records what happens when one run of the result job cannot finish within
// the lease: it runs three claims with a lease given by TRADING_REVIEW_MEASURE_LEASE, shorter than the work.
func TestNormalizationResultSizeBeyondLease(t *testing.T) {
	shapes := sizedShapes(t)
	lease, err := time.ParseDuration(os.Getenv("TRADING_REVIEW_MEASURE_LEASE"))
	if err != nil {
		t.Skip("set TRADING_REVIEW_MEASURE_LEASE to a lease shorter than the work")
	}
	for _, shape := range shapes {
		dir := generateSized(t, shape)
		for _, version := range sizedPins {
			t.Run(shape.String()+"/"+version.name, func(t *testing.T) {
				// The receiver requires a lease of at least 45 request timeouts.
				r := newSizedRig(t, version.pin, readSized(t, dir, version.name), lease, lease/45)
				for claim := 1; claim <= 3; claim++ {
					took, err := r.tick(t)
					// A run that could not record its end leaves a lease that has to end before another claim.
					time.Sleep(time.Until(time.Now().Add(lease - took)))
					got := r.received(t)
					t.Logf("LEASE shape=%v version=%s lease=%v claim=%d tickMs=%d dispatch=%s session=%s last=%q "+
						"staging=%q stagedItems=%d resultAttempts=%d fetches=%d err=%v", shape, version.name, lease, claim,
						took.Milliseconds(), got.dispatch, got.session, got.last, got.staging, got.items,
						r.count(t, `SELECT result_attempt_count FROM trading_normalization_dispatches`), r.results.fetches, err)
					if got.dispatch != "RESULT_READY" {
						return
					}
					r.due(t)
				}
			})
		}
	}
}

// TestNormalizationResultSizeStagedChecks times every reference check on a kept stage that has no planner
// statistics, with and without nested loops, so that a plan that grows with the square of the result shows. The
// stage is left by holding publication of a claim. It also times one paged read of the largest sections.
func TestNormalizationResultSizeStagedChecks(t *testing.T) {
	shapes := sizedShapes(t)
	budget, err := time.ParseDuration(os.Getenv("TRADING_REVIEW_MEASURE_STAGE_BUDGET"))
	if err != nil {
		t.Skip("set TRADING_REVIEW_MEASURE_STAGE_BUDGET to the time one claim gets to receive the stage")
	}
	// The statements of the checks are taken from a claim over the smallest V2 result.
	var captured []tracedQuery
	t.Run("statements", func(t *testing.T) {
		dir := generateSized(t, sizedShape{units: 1, allocations: 2})
		r := newSizedRig(t, normalizationrun.ResultPinV2, readSized(t, dir, "v2"), sizedResultLease, sizedRequestTimeout)
		r.pause(t, true)
		if _, err := r.tick(t); err != nil {
			t.Fatal(err)
		}
		captured = r.trace.all()
	})
	for _, shape := range shapes {
		dir := generateSized(t, shape)
		t.Run(shape.String(), func(t *testing.T) {
			r := newSizedRig(t, normalizationrun.ResultPinV2, readSized(t, dir, "v2"), budget, budget/45)
			r.ddl(t, `ALTER TABLE trading_normalization_staged_items SET (autovacuum_enabled=false)`)
			r.pause(t, true)
			// The claim is canceled at the budget when the checks do not finish.
			_, tickErr := r.tick(t)
			t.Logf("STAGED shape=%v budget=%v err=%v", shape, budget, tickErr)
			var run string
			if err := r.pool.QueryRow(r.ctx, `SELECT run_id::text FROM trading_normalization_result_staging
WHERE base_json IS NOT NULL`).Scan(&run); err != nil {
				t.Fatal("the stage is not complete", err)
			}
			planners := []string{"off", "on"}
			if os.Getenv("TRADING_REVIEW_MEASURE_NESTLOOP") == "off" {
				planners = planners[:1]
			}
			for _, planner := range planners {
				total := time.Duration(0)
				for _, check := range sizedChecks {
					if only := os.Getenv("TRADING_REVIEW_MEASURE_CHECK"); only != "" && only != check.name {
						continue
					}
					total += r.stagedCheck(t, shape, check.name, check.text, planner, run, captured)
				}
				t.Logf("STAGED-TOTAL shape=%v nestloop=%s ms=%d", shape, planner, total.Milliseconds())
			}
			stage := testsupport.NewResults(r.pool).Stage(r.ctx, run)
			for _, section := range []string{sectionCanonicalRecords, sectionSourceEvidenceSnapshots, sectionReviewUnits} {
				rows, started := 0, time.Now()
				if err := stage.Visit(section, func(testsupport.StagedItem) error { rows++; return nil }); err != nil {
					t.Fatal(err)
				}
				t.Logf("PAGES shape=%v section=%s rows=%d ms=%d", shape, section, rows, time.Since(started).Milliseconds())
			}
		})
	}
}

// stagedCheck runs one captured check against a kept stage and returns the time it took.
func (r sizedRig) stagedCheck(t *testing.T, shape sizedShape, name, text, planner, run string,
	captured []tracedQuery,
) time.Duration {
	t.Helper()
	var query string
	var args []any
	for _, q := range captured {
		if strings.Contains(q.sql, text) {
			query, args = q.sql, append([]any{run}, q.args[1:]...)
			break
		}
	}
	if query == "" {
		t.Fatal("no statement was captured for", name)
	}
	connection, err := r.pool.Acquire(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Release()
	if _, err := connection.Exec(r.ctx, `SET statement_timeout=120000; SET enable_nestloop=`+planner); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := connection.Exec(r.ctx, `RESET statement_timeout; RESET enable_nestloop`); err != nil {
			t.Error(err)
		}
	}()
	// The plan without execution also explains a statement that does not finish.
	if os.Getenv("TRADING_REVIEW_MEASURE_PLAN_TEXT") == "1" {
		rows, err := connection.Query(r.ctx, "EXPLAIN "+query, args...)
		if err != nil {
			t.Fatal(err)
		}
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("STAGED-PLAN shape=%v check=%s nestloop=%s\n%s", shape, name, planner, strings.Join(lines, "\n"))
	}
	var broken bool
	started := time.Now()
	err = connection.QueryRow(r.ctx, query, args...).Scan(&broken)
	took := time.Since(started)
	t.Logf("STAGED-CHECK shape=%v check=%s nestloop=%s ms=%d err=%v", shape, name, planner,
		took.Milliseconds(), err)
	if broken {
		t.Fatal("a check refuses a stage it has to accept", name)
	}
	return took
}

func (r sizedRig) text(t *testing.T, query string) string {
	t.Helper()
	var value string
	if err := r.pool.QueryRow(r.ctx, query).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}
