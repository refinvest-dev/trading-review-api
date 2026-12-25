package importcreate_test

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

// The foreign keys of trading_ledger_allocations have no index of their own in Core V5: its primary key starts with
// revision_id, so a removed record or Review Unit makes PostgreSQL read every allocation of the Revision.
const (
	allocationRecordIndex = `CREATE INDEX trading_ledger_allocations_record_idx
    ON trading_ledger_allocations(revision_id, record_id)`
	allocationUnitIndex = `CREATE INDEX trading_ledger_allocations_unit_idx
    ON trading_ledger_allocations(revision_id, review_unit_id)`
)

// How long the Book deletion takes on a large Revision, statement by statement, with and without those indexes.
// Nothing here asserts a timing, and no tick has the limit of the Worker. The settings of the publication
// measurement apply, and:
//
//	TRADING_REVIEW_MEASURE_LEDGER_DELETION=1
//	TRADING_REVIEW_MEASURE_INDEXES=none,record,unit,both
func TestLedgerDeletionSizeMeasurement(t *testing.T) {
	if os.Getenv("TRADING_REVIEW_MEASURE_LEDGER_DELETION") != "1" {
		t.Skip("set TRADING_REVIEW_MEASURE_LEDGER_DELETION=1 for the local deletion measurement")
	}
	indexes := map[string][]string{"none": nil, "record": {allocationRecordIndex}, "unit": {allocationUnitIndex},
		"both": {allocationRecordIndex, allocationUnitIndex}}
	names := os.Getenv("TRADING_REVIEW_MEASURE_INDEXES")
	if names == "" {
		names = "none,both"
	}

	for _, shape := range sizedShapes(t) {
		payload := readSized(t, generateSized(t, shape), "v2")
		for _, name := range strings.Split(names, ",") {
			added, known := indexes[name]
			if !known {
				t.Fatal("unknown index set", name)
			}
			for round := range measuredRounds() {
				t.Run(shape.String()+"/"+name+"/"+strconv.Itoa(round), func(t *testing.T) {
					measureLedgerDeletion(t, payload, added)
				})
			}
		}
	}
}

func measureLedgerDeletion(t *testing.T, payload []byte, indexes []string) {
	t.Helper()
	published := newSizedRig(t, normalizationrun.ResultPinV2, payload, sizedResultLease, sizedRequestTimeout)
	for _, index := range indexes {
		published.ddl(t, index)
	}
	took, err := published.tick(t)
	if err != nil {
		t.Fatal("publish the Revision:", err)
	}
	r := openAnalysis(t, published.resultRig, published.revisionOf(t, published.session))
	t.Logf("LEDGER publishMs=%d records=%d units=%d allocations=%d", took.Milliseconds(),
		published.count(t, `SELECT count(*) FROM trading_ledger_revision_records`),
		published.count(t, `SELECT count(*) FROM trading_ledger_review_units`),
		published.count(t, `SELECT count(*) FROM trading_ledger_allocations`))
	published.installDeletion(t)
	if _, err := scopeDeletions()["Book"].admit(t, r)(); err != nil {
		t.Fatal("admit the deletion", err)
	}
	explainLedgerPurge(t, r)

	trace := &queryTrace{}
	config := r.pool.Config()
	config.ConnConfig.Tracer = trace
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
	worker, err := bootstrap.NewBookDeletionWorker(pool, runner)
	if err != nil {
		t.Fatal(err)
	}
	step := deletion.NewBookCycle(worker, everythingAbsent()).Tick
	var longest time.Duration
	r.finishDeletion(t, deleteRequestID, func() tick {
		return func(ctx context.Context, _ time.Duration) error {
			started := time.Now()
			err := step(ctx, 30*time.Minute)
			longest = max(longest, time.Since(started))
			return err
		}
	}, nil)

	statements := map[string]time.Duration{}
	for _, q := range trace.all() {
		if table, ok := strings.CutPrefix(q.sql, "DELETE FROM trading_"); ok && q.took() > 50*time.Millisecond {
			statements[strings.Fields(table)[0]] += q.took()
		}
	}
	t.Logf("DELETION longestTickMs=%d statementMs=%s", longest.Milliseconds(), milliseconds(statements))
}

// explainLedgerPurge shows which foreign key a removal waits for, and rolls it back.
func explainLedgerPurge(t *testing.T, r analysisRig) {
	t.Helper()
	tx, err := r.pool.Begin(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	for _, table := range []string{"analytics_supplement", "allocations", "revision_records", "review_units"} {
		rows, err := tx.Query(r.ctx, `EXPLAIN (ANALYZE) DELETE FROM trading_ledger_`+table)
		if err != nil {
			t.Fatal(table, err)
		}
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(table, err)
		}
		for _, line := range lines {
			if strings.HasPrefix(line, "Trigger") || strings.HasPrefix(line, "Execution") {
				t.Logf("EXPLAIN %s: %s", table, line)
			}
		}
	}
}
