package importcreate_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
)

func (h *harness) listSessions(t *testing.T) importsession.List {
	t.Helper()
	module, err := tradingrecord.New(h.pool)
	if err != nil {
		t.Fatal(err)
	}

	list, err := module.NewImportSessionList(h.runner, func() time.Time { return instant })
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func (h *harness) seedSessionList(t *testing.T, n int) {
	t.Helper()
	pins := profile("TRADING_DATA_POLICY_V1")
	_, err := h.pool.Exec(h.ctx, `
INSERT INTO trading_import_sessions
(id,trading_book_id,owner_member_id,source_timezone,review_timezone,declared_position_mode,
 data_policy_version,retention_policy,masking_policy_version,evidence_retention,deletion_policy_version,
 version_set_json,status,created_at,updated_at)
SELECT id,$1,$2,'UTC','Asia/Seoul','ONE_WAY',$3,$4,$5,$6,$7,$8,'RECEIVED',$9,$9
FROM generate_series(1,$10::int) id`,
		bookID, owner, pins.DataPolicyVersion, pins.RetentionPolicy, pins.MaskingPolicyVersion,
		pins.EvidenceRetention, pins.DeletionPolicyVersion, pins.VersionSetJSON, instant, n)
	if err != nil {
		t.Fatal(err)
	}
}

func TestImportSessionListPagesAndScope(t *testing.T) {
	h := admissionSetup(t)
	list := h.listSessions(t)
	request := importsession.ListQuery{OwnerID: "9007199254740993", BookID: "9223372036854775807", Size: 2}

	exec := func(sql string) {
		t.Helper()
		if _, err := h.other.Exec(h.ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	checkPage := func(input importsession.ListQuery, total int64, ids ...string) {
		t.Helper()
		page, err := list(h.ctx, input)
		if err != nil || page.Total != total || page.Page != input.Page || page.Size != input.Size ||
			page.Items == nil || len(page.Items) != len(ids) {
			t.Fatalf("page result: total=%d items=%d page=%d size=%d err=%v", page.Total, len(page.Items), page.Page, page.Size, err)
		}
		for i, id := range ids {
			if page.Items[i].ID != id || page.Items[i].TradingBookID != input.BookID {
				t.Fatalf("unexpected Session at %d: %s", i, page.Items[i].ID)
			}
		}
	}
	checkError := func(input importsession.ListQuery, want error) {
		t.Helper()
		page, err := list(h.ctx, input)
		if !errors.Is(err, want) || page.Items != nil || page.Total != 0 {
			t.Fatalf("page error = %v, want %v with no partial page", err, want)
		}
	}

	checkPage(request, 0)
	h.seedSessionList(t, 5)
	exec(`UPDATE trading_import_sessions SET created_at=created_at+interval '1 day' WHERE id=1;
UPDATE trading_import_sessions SET deletion_pending=true WHERE id=4;
INSERT INTO trading_deleted_resources VALUES (9007199254740993,'TRADING_IMPORT_SESSION',3,1),
 (9007199254740994,'TRADING_IMPORT_SESSION',2,1)`)
	checkPage(request, 3, "1", "5")
	last := request
	last.Page = 1
	checkPage(last, 3, "2")
	last.Page, last.Size = importsession.MaxPage, importsession.MaxPageSize
	checkPage(last, 3)

	for _, query := range []importsession.ListQuery{
		{OwnerID: request.OwnerID, BookID: request.BookID, Page: -1, Size: 2},
		{OwnerID: request.OwnerID, BookID: request.BookID, Page: importsession.MaxPage + 1, Size: 2},
		{OwnerID: request.OwnerID, BookID: request.BookID},
		{OwnerID: request.OwnerID, BookID: request.BookID, Size: importsession.MaxPageSize + 1},
		{OwnerID: request.OwnerID, BookID: "01", Size: 2},
		{OwnerID: request.OwnerID, BookID: "9223372036854775808", Size: 2},
		{OwnerID: "+1", BookID: request.BookID, Size: 2},
	} {
		checkError(query, importsession.ErrInvalidArgument)
	}
	checkError(importsession.ListQuery{OwnerID: request.OwnerID, BookID: "700", Size: 2}, importsession.ErrNotFound)
	foreign := request
	foreign.OwnerID = "9007199254740994"
	checkError(foreign, importsession.ErrNotFound)

	exec(`UPDATE trading_books SET status='ARCHIVED'`)
	checkError(request, importsession.ErrDeleted)
	checkError(foreign, importsession.ErrNotFound)
	exec(`UPDATE trading_books SET status='ACTIVE'; UPDATE trading_accounts SET status='ARCHIVED'`)
	checkError(request, importsession.ErrDeleted)
	exec(`UPDATE trading_accounts SET status='ACTIVE';
INSERT INTO trading_deleted_resources VALUES (9007199254740993,'TRADING_ACCOUNT',
 (SELECT account_id FROM trading_books WHERE id=9223372036854775807),1)`)
	checkError(request, importsession.ErrDeleted)

	exec(`INSERT INTO trading_deleted_resources VALUES (9007199254740993,'TRADING_BOOK',700,1)`)
	purged := request
	purged.BookID = "700"
	checkError(purged, importsession.ErrDeleted)
	purged.OwnerID = foreign.OwnerID
	checkError(purged, importsession.ErrNotFound)

	ctx, cancel := context.WithCancel(h.ctx)
	cancel()
	if _, err := list(ctx, request); !errors.Is(err, context.Canceled) {
		t.Fatal("list did not propagate cancellation", err)
	}
}

const publishListSession = `
INSERT INTO trading_ledger_revisions VALUES('12345678-1234-4234-8234-123456789012',1,9223372036854775807,
 '{"qualityStatus":"ACCEPTABLE","rowCountsByArtifactRole":{},"ignoredNonTradingRowCounts":{},"validationIssues":[],
   "reconciliationStatusCounts":{},"excludedReasonCounts":{}}', '["EXECUTION_ORIGIN_KNOWN"]','2026-11-19T13:00:00Z');
UPDATE trading_import_sessions SET status='ACCEPTED',
 created_ledger_revision_id='12345678-1234-4234-8234-123456789012' WHERE id=1;`

func TestImportSessionListFailsTheWholePageOnCorruptStoredProjection(t *testing.T) {
	h := admissionSetup(t)
	h.seedSessionList(t, 2)
	if _, err := h.pool.Exec(h.ctx, publishListSession); err != nil {
		t.Fatal(err)
	}
	list := h.listSessions(t)
	input := importsession.ListQuery{OwnerID: request().OwnerID, BookID: request().BookID, Size: 2}
	page, err := list(h.ctx, input)
	if err != nil || len(page.Items) != 2 || page.Items[1].Status != "ACCEPTED" {
		t.Fatal("list lost the stored ACCEPTED projection", err)
	}

	get := h.getSession(t)
	view, err := get(h.ctx, importsession.Query{OwnerID: input.OwnerID, SessionID: "1"})
	if err != nil || !reflect.DeepEqual(view, page.Items[1]) {
		t.Fatal("accepted list item and single GET differ", err)
	}
	for _, sql := range []string{
		`UPDATE trading_import_sessions SET created_ledger_revision_id=NULL WHERE id=1`,
		`UPDATE trading_import_sessions SET created_ledger_revision_id='12345678-1234-4234-8234-123456789012' WHERE id=1;
UPDATE trading_ledger_revisions SET quality_report_json=jsonb_set(quality_report_json,'{validationIssues}','null')`,
	} {
		if _, err := h.pool.Exec(h.ctx, sql); err != nil {
			t.Fatal(err)
		}
		page, err := list(h.ctx, input)
		if !errors.Is(err, importsession.ErrIntegrity) || page.Items != nil {
			t.Fatal("list returned a partial page for corrupt data", err)
		}
	}
}

func TestImportSessionListKeepsOneSnapshotDuringPublicationAndDeletion(t *testing.T) {
	h := admissionSetup(t)
	h.seedSessionList(t, 2)
	// The view pauses the real statement while the writer commits. The advisory
	// lock is confined to this disposable schema and never enters product SQL.
	if _, err := h.pool.Exec(h.ctx, `
INSERT INTO trading_source_artifacts VALUES(701,1,'TRADE_HISTORY',NULL,'text/csv',10,repeat('a',64),'AUTO','ACTIVE',
 '2026-11-19T13:00:00Z','2026-11-19T11:30:00Z',NULL,'synthetic-key',decode('01','hex'),'synthetic-version');
ALTER TABLE trading_source_artifacts RENAME TO fixture_source_artifacts;
CREATE FUNCTION wait_for_list_writer() RETURNS boolean LANGUAGE plpgsql VOLATILE AS $$
BEGIN PERFORM pg_advisory_xact_lock(hashtext(current_schema()),93); RETURN true; END;
$$;
CREATE VIEW trading_source_artifacts AS
SELECT * FROM fixture_source_artifacts WHERE wait_for_list_writer();`); err != nil {
		t.Fatal(err)
	}
	list := h.listSessions(t)
	input := importsession.ListQuery{OwnerID: request().OwnerID, BookID: request().BookID, Size: 2}

	writer, err := h.other.Begin(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Rollback(h.ctx)
	if _, err := writer.Exec(h.ctx, `SELECT pg_advisory_xact_lock(hashtext(current_schema()),93)`); err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		page importsession.Page
		err  error
	}
	result := make(chan outcome, 1)
	ctx, cancel := context.WithTimeout(h.ctx, 8*time.Second)
	done := make(chan struct{})
	defer func() {
		cancel()
		<-done
	}()
	go func() {
		defer close(done)
		page, err := list(ctx, input)
		result <- outcome{page, err}
	}()

	wait := time.NewTicker(10 * time.Millisecond)
	defer wait.Stop()
	for {
		var blocked bool
		err := writer.QueryRow(ctx, `SELECT EXISTS (
SELECT 1 FROM pg_locks WHERE locktype='advisory' AND objsubid=2 AND objid=93 AND NOT granted
AND classid::bigint=(hashtext(current_schema())::bigint & 4294967295))`).Scan(&blocked)
		if err != nil {
			t.Fatal("could not observe the list statement waiting", err)
		}
		if blocked {
			break
		}
		select {
		case <-wait.C:
		case <-ctx.Done():
			t.Fatal("list statement did not reach the snapshot checkpoint")
		}
	}
	if _, err := writer.Exec(ctx, publishListSession+`
INSERT INTO trading_deleted_resources VALUES (9007199254740993,'TRADING_IMPORT_SESSION',2,1);
UPDATE fixture_source_artifacts SET retention_status='DELETED', deleted_at='2026-11-19T12:00:00Z',
 object_key=NULL, wrapped_dek=NULL, key_version=NULL WHERE id=701;`); err != nil {
		t.Fatal(err)
	}
	if err := writer.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	before := <-result
	if before.err != nil || before.page.Total != 2 || len(before.page.Items) != 2 ||
		before.page.Items[0].ID != "2" || before.page.Items[1].Status != "RECEIVED" ||
		len(before.page.Items[1].Artifacts) != 1 || !before.page.Items[1].Artifacts[0].RawReparseAvailable {
		t.Fatal("in-flight page mixed the two snapshots", before.err)
	}
	after, err := list(h.ctx, input)
	if err != nil || after.Total != 1 || len(after.Items) != 1 || after.Items[0].ID != "1" ||
		after.Items[0].Status != "ACCEPTED" || after.Items[0].CreatedLedgerRevisionID == nil ||
		len(after.Items[0].QualitySummary) == 0 || len(after.Items[0].Artifacts) != 1 ||
		after.Items[0].Artifacts[0].RawReparseAvailable || after.Items[0].Artifacts[0].DeletedAt == nil {
		t.Fatal("new page missed the committed publication, Session deletion, or raw purge", err)
	}
}

func (h *harness) publishLargeSessionList(t *testing.T, issueCount, afterID int, field string) {
	t.Helper()
	_, err := h.pool.Exec(h.ctx, `
INSERT INTO trading_ledger_revisions
SELECT ('12345678-1234-4234-8234-' || lpad(s.id::text,12,'0'))::uuid,s.id,s.trading_book_id,
 '{"qualityStatus":"ACCEPTABLE","rowCountsByArtifactRole":{},"ignoredNonTradingRowCounts":{},
   "reconciliationStatusCounts":{},"excludedReasonCounts":{}}'::jsonb ||
 jsonb_build_object('validationIssues', (SELECT jsonb_agg(jsonb_build_object(
    'code','TEST_QUALITY_ISSUE','severity','WARNING','artifactRole','TRADE_HISTORY','sourceRowNumber',i,
    'field',$3::text)) FROM generate_series(1,$1::int) i)),
 '["EXECUTION_ORIGIN_KNOWN"]','2026-11-19T13:00:00Z' FROM trading_import_sessions s
WHERE s.id>$2`, issueCount, afterID, field)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.pool.Exec(h.ctx, `
UPDATE trading_import_sessions s SET status='ACCEPTED',created_ledger_revision_id=r.id
FROM trading_ledger_revisions r WHERE r.import_session_id=s.id`)
	if err != nil {
		t.Fatal(err)
	}
}

func TestImportSessionListReturnsFullMaximumPage(t *testing.T) {
	h := admissionSetup(t)
	const sessionCount = 10_000
	h.seedSessionList(t, sessionCount)
	// Use a moderately large report so the shared CI runner can exercise the whole page.
	const issueCount = 512
	h.publishLargeSessionList(t, issueCount, sessionCount-importsession.MaxPageSize, strings.Repeat("x", 80))
	_, err := h.pool.Exec(h.ctx, `
CREATE INDEX trading_import_book_created_idx ON trading_import_sessions(trading_book_id, created_at DESC, id DESC);
ANALYZE trading_import_sessions;
ANALYZE trading_ledger_revisions`)
	if err != nil {
		t.Fatal(err)
	}
	list := h.listSessions(t)
	input := importsession.ListQuery{OwnerID: request().OwnerID, BookID: request().BookID, Size: importsession.MaxPageSize}

	started := time.Now()
	page, err := list(h.ctx, input)
	elapsed := time.Since(started)
	if err != nil || page.Total != sessionCount || len(page.Items) != importsession.MaxPageSize ||
		page.Items[0].ID != "10000" || page.Items[99].ID != "9901" {
		t.Fatal("large quality projections were dropped or shortened", err)
	}
	qualityBytes := 0
	for _, item := range page.Items {
		if strings.Count(string(item.QualitySummary), "TEST_QUALITY_ISSUE") != issueCount {
			t.Fatal("quality report was cut")
		}
		qualityBytes += len(item.QualitySummary)
	}
	t.Logf("in-process query: %d items, %d quality bytes, %v", len(page.Items), qualityBytes, elapsed)

	input.Page = 99
	started = time.Now()
	page, err = list(h.ctx, input)
	elapsed = time.Since(started)
	if err != nil || page.Total != sessionCount || len(page.Items) != importsession.MaxPageSize ||
		page.Items[0].ID != "100" || page.Items[99].ID != "1" {
		t.Fatal("deep offset missed the last page", err)
	}
	t.Logf("in-process query: offset 9900, %d items, %v", len(page.Items), elapsed)

	input.Page = importsession.MaxPage
	started = time.Now()
	page, err = list(h.ctx, input)
	elapsed = time.Since(started)
	if err != nil || page.Total != sessionCount || page.Items == nil || len(page.Items) != 0 {
		t.Fatal("maximum offset lost the accurate count", err)
	}
	t.Logf("in-process query: maximum offset, %d items, %v", len(page.Items), elapsed)
}
