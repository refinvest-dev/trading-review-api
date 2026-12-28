package importcreate_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ledgerread"
)

// This local measurement reads the largest page of 100 Revisions over TLS from disposable PostgreSQL data. Each
// shape is <records>x<units>x<issues> of one Revision. The results are observations, with no timing assertions.
func TestLedgerRevisionListMeasurement(t *testing.T) {
	if os.Getenv("TRADING_REVIEW_MEASURE_LEDGER_LIST") != "1" {
		t.Skip("set TRADING_REVIEW_MEASURE_LEDGER_LIST=1 for the local sizing measurement")
	}
	text := os.Getenv("TRADING_REVIEW_MEASURE_LEDGER_SHAPES")
	if text == "" {
		text = "6x1x0,6x1x15000,2000x200x100"
	}
	for _, shape := range strings.Split(text, ",") {
		t.Run(shape, func(t *testing.T) {
			var records, units, issues int
			if _, err := fmt.Sscanf(shape, "%dx%dx%d", &records, &units, &issues); err != nil {
				t.Fatal(err)
			}
			r := newLedgerRig(t, normalizationrun.ResultPinV2, overlapV2Path)
			long, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			t.Cleanup(cancel)
			r.ctx = long
			r.fillBook(t, records, units, issues)

			s := ledgerServer(t, r.pool, ledgerread.MaxListResponseBytes, func(o *tradingrecord.OwnerQueryAdmissionOptions) {
				o.RequestTimeout = time.Minute
			})
			s.measure(t, "single", ledgerGetPath+"00000000-0000-4000-8000-000000000050", ledgerGetScope, 1)
			s.measure(t, "page of 20", ledgerListPath(r.book), ledgerListScope, 1)
			s.measure(t, "page of 100", ledgerListPath(r.book)+"?size=100", ledgerListScope, 1)
			s.measure(t, "two pages of 100", ledgerListPath(r.book)+"?size=100", ledgerListScope, 2)
		})
	}
}

// fillBook adds 100 Revisions of the given shape, each with rows of its own. They reuse the Session, Run and
// evidence of the first Revision, which the unique keys of the schema would refuse.
func (r ledgerRig) fillBook(t *testing.T, records, units, issues int) {
	t.Helper()
	source := r.revisionOf(t, r.session)
	for _, statement := range []string{
		`DO $$ DECLARE c record; BEGIN FOR c IN SELECT conrelid::regclass AS relation,conname FROM pg_constraint
 WHERE connamespace=current_schema()::regnamespace AND (contype='f' AND conrelid IN ('trading_records'::regclass,
  'trading_ledger_revision_records'::regclass,'trading_ledger_review_units'::regclass)
  OR contype='u' AND conrelid IN ('trading_ledger_revisions'::regclass,'trading_records'::regclass) AND conname NOT LIKE '%revision_number%'
   AND NOT EXISTS (SELECT 1 FROM pg_constraint f WHERE f.contype='f' AND f.conindid=pg_constraint.conindid))
 LOOP EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I CASCADE',c.relation,c.conname); END LOOP; END $$`,
		fmt.Sprintf(`INSERT INTO trading_ledger_revisions
SELECT (jsonb_populate_record(v,jsonb_build_object('id','00000000-0000-4000-8000-'||lpad(i::text,12,'0'),'revision_number',i+10,
 'counts_json',v.counts_json||'{"canonicalRecordCount":%d,"reviewUnitCount":%d}',
 'quality_report_json',v.quality_report_json||jsonb_build_object('validationIssues',(SELECT COALESCE(jsonb_agg(
   '{"code":"X","severity":"ERROR","artifactRole":"TRADE_HISTORY"}'::jsonb),'[]') FROM generate_series(1,%d)))))).*
FROM trading_ledger_revisions v, generate_series(1,100) i WHERE v.id='%s'`, records, units, issues, source),
		fmt.Sprintf(`INSERT INTO trading_records SELECT x.trading_book_id,'m-'||i||'-'||j,x.source_evidence_snapshot_id,x.record_hash,x.record_json
FROM (SELECT * FROM trading_records WHERE record_json->>'recordType'='EXECUTION' LIMIT 1) x,generate_series(1,100) i,generate_series(1,%d) j`, records),
		`INSERT INTO trading_ledger_revision_records(revision_id,trading_book_id,record_id,semantic_order_key,source_evidence_snapshot_id)
SELECT ('00000000-0000-4000-8000-'||lpad(split_part(record_id,'-',2),12,'0'))::uuid,trading_book_id,record_id,record_id,source_evidence_snapshot_id
FROM trading_records WHERE record_id LIKE 'm-%'`,
		fmt.Sprintf(`INSERT INTO trading_ledger_review_units SELECT ('00000000-0000-4000-8000-'||lpad(i::text,12,'0'))::uuid,'u-'||j,x.unit_json
FROM (SELECT unit_json FROM trading_ledger_review_units LIMIT 1) x,generate_series(1,100) i,generate_series(1,%d) j`, units),
	} {
		r.ddl(t, statement)
	}
	for _, table := range []string{"trading_ledger_revisions", "trading_records", "trading_ledger_revision_records", "trading_ledger_review_units"} {
		r.ddl(t, "VACUUM ANALYZE "+table)
	}
	t.Logf("average stored bytes: record %d, unit %d",
		r.count(t, `SELECT avg(pg_column_size(record_json))::int FROM trading_records WHERE record_id LIKE 'm-%'`),
		r.count(t, `SELECT avg(pg_column_size(unit_json))::int FROM trading_ledger_review_units`))
}

func (s ledgerHTTP) measure(t *testing.T, name, path, scope string, concurrent int) {
	t.Helper()
	requests := make([]*http.Request, concurrent)
	for i := range requests {
		requests[i] = s.request(t, path, s.sign(ledgerAudience, scope), nil)
	}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	ctx, stop := context.WithCancel(t.Context())
	peak := make(chan uint64, 1)
	go sampleListHeap(ctx, before.HeapAlloc, peak)

	started := time.Now()
	var group sync.WaitGroup
	for _, request := range requests {
		group.Go(func() {
			response, err := s.server.Client().Do(request)
			if err != nil {
				t.Error(err)
				return
			}
			defer response.Body.Close()
			length, err := io.Copy(io.Discard, response.Body)
			if err != nil || response.StatusCode != http.StatusOK {
				t.Errorf("%s: HTTP %d after %v, %d bytes, %v", name, response.StatusCode, time.Since(started), length, err)
				return
			}
			t.Logf("%s: %d bytes in %v", name, length, time.Since(started).Round(time.Millisecond))
		})
	}
	group.Wait()
	stop()
	runtime.ReadMemStats(&after)
	t.Logf("%s: peak heap above baseline %d MiB", name, (max(<-peak, after.HeapAlloc)-before.HeapAlloc)>>20)
}
