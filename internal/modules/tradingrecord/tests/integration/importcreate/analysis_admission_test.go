package importcreate_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	analysis "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/bookdeletion"
	testpostgres "github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

// ADR-102 admission on Revisions this service published itself.

const (
	analysisKeyVectorPath = "../../../../analysis/admission/testdata/analysis-admission-keys-v1.json"
	analysisVersionHash   = "77d20915f6440914bc08e38b86649ca3e3eef9cb197c1f1086fe8d10d714672d"
	analysisConfigHash    = "cb99a38fd6d1506e6b6d1fc91fafee0b40b13ec946219eac8abeee06ea1ce1af"
	analysisTimeout       = 90 * time.Minute
	// analysisMaxTrades is far over what a test that is not about the limit has.
	analysisMaxTrades = 100_000

	migrationRoot = "../../../../../../migrations/"
)

// analysisConfigJSON is the config whose hash the fixed vector carries.
const analysisConfigJSON = `{"schemaVersion":1,
"analysisPeriod":{"startInclusive":"2025-01-01T00:00:00Z","endExclusive":"2025-02-01T00:00:00Z"},
"reviewTimezone":"UTC","timezoneDatabaseVersion":"2025a","outcomeBasis":"NET_TRADING_PNL",
"fundingTreatment":"EXCLUDED","eligibleReviewUnitPolicy":"COMPLETE_AND_RECONCILED_ONLY",
"reversalTreatment":"SEPARATE","reentryWindow":"PT30M",
"baselinePolicy":"PRIOR_PERIOD_SAME_INSTRUMENT_DIRECTION",
"metricMinimums":{"reentryEligibleLosses":1,"exposurePairs":2,"priorBaselineEpisodes":3,"holdingWins":2,"holdingLosses":2},
"findingMinimums":{"reentryEligibleLosses":5,"exposurePairs":5,"holdingWins":5,"holdingLosses":5}}`

// A candidate of the Auth-owned function, in the shape of the Import admission one.
const analysisAuthoritySchema = `
CREATE FUNCTION lock_trading_analysis_admit_member(target bigint, approved bigint) RETURNS boolean
LANGUAGE SQL VOLATILE SECURITY DEFINER SET search_path=pg_catalog,pg_temp
RETURN (SELECT CASE WHEN NOT allowed THEN false WHEN revision=approved THEN true ELSE NULL END
        FROM auth_member_access WHERE member_id=target FOR SHARE);`

type analysisRig struct {
	resultRig
	revision string
	ids      *atomic.Int64
	admit    analysis.Admit
}

const firstAnalysisRunID int64 = 9007199254750001

// newAnalysisRig publishes a V2 Revision and installs the Run storage.
func newAnalysisRig(t *testing.T) analysisRig {
	t.Helper()
	r, revision := publishedForAnalysis(t)

	return analysisOver(t, r, revision)
}

// analysisOver adds what admission needs to a published Revision.
func analysisOver(t *testing.T, r resultRig, revision string) analysisRig {
	t.Helper()
	bookdeletion.InstallRequests(t, r.ctx, r.pool)
	r.installMigrations(t, "tradingrecord/0011_run_identity_guard.sql",
		"analysis/0003_run_identities_book_deletion_inventory.sql", "analysis/0002_session_deletion_inventory.sql",
		"analysis/0004_run_admission.sql", "analysis/0005_run_deletion.sql")
	return openAnalysis(t, r, revision)
}

func openAnalysis(t *testing.T, r resultRig, revision string) analysisRig {
	t.Helper()
	r.ddl(t, analysisAuthoritySchema)
	a := analysisRig{resultRig: r, revision: revision, ids: new(atomic.Int64)}
	a.ids.Store(firstAnalysisRunID - 1)
	a.admit = a.admission(t, r, r.runner)
	return a
}

func (r resultRig) installMigrations(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		ddl, err := os.ReadFile(migrationRoot + name)
		if err != nil {
			t.Fatal(err)
		}
		r.ddl(t, string(ddl))
	}
}

func approvedVersionSet(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(analysisKeyVectorPath)
	if err != nil {
		t.Fatal(err)
	}
	var vector struct {
		AnalyticsVersionSet struct {
			Value json.RawMessage `json:"value"`
		} `json:"analyticsVersionSet"`
	}
	if err := json.Unmarshal(raw, &vector); err != nil {
		t.Fatal(err)
	}
	return vector.AnalyticsVersionSet.Value
}

// admission composes the capability the way bootstrap does, on the given pool and Runner.
func (a analysisRig) admission(t *testing.T, on resultRig, runner *database.Runner) analysis.Admit {
	t.Helper()
	return a.admissionWith(t, on, runner, analysisMaxTrades)
}

func (a analysisRig) admissionWith(t *testing.T, on resultRig, runner *database.Runner, maxTrades int64) analysis.Admit {
	t.Helper()
	admit, err := bootstrap.NewAnalysisAdmission(on.pool, runner, admissionSettings(t, maxTrades),
		func(context.Context) (int64, error) { return a.ids.Add(1), nil })
	if err != nil {
		t.Fatal(err)
	}
	return admit
}

func admissionSettings(t *testing.T, maxTrades int64) config.AnalysisAdmission {
	t.Helper()
	file := filepath.Join(t.TempDir(), "version-set.json")
	if err := os.WriteFile(file, approvedVersionSet(t), 0600); err != nil {
		t.Fatal(err)
	}
	return config.AnalysisAdmission{
		VersionSetFile: file, TimezoneDatabaseVersion: "2025a", PreparationTimeout: analysisTimeout, MaxTrades: maxTrades,
	}
}

func (a analysisRig) command(key string) analysis.Command {
	return analysis.Command{
		OwnerID: owner, MemberRevision: 1, RevisionID: a.revision, Key: key,
		AnalysisConfig: []byte(analysisConfigJSON),
	}
}

func (a analysisRig) mustAdmit(t *testing.T, cmd analysis.Command) analysis.Run {
	t.Helper()
	run, err := a.admit(a.ctx, cmd)
	if err != nil {
		t.Fatalf("admit %s: %v", cmd.Key, err)
	}
	return run
}

func (a analysisRig) mustRefuse(t *testing.T, cmd analysis.Command, want error) {
	t.Helper()
	if run, err := a.admit(a.ctx, cmd); !errors.Is(err, want) || !reflect.DeepEqual(run, analysis.Run{}) {
		t.Fatalf("admit %s = %+v, %v; want %v", cmd.Key, run, err, want)
	}
}

// mustStore checks the rows of one admission: an identity, a Run, its Dispatch and the keys.
func (a analysisRig) mustStore(t *testing.T, runs, keys int) {
	t.Helper()
	for table, want := range map[string]int{
		"trading_analysis_run_identities": runs, "trading_analysis_runs": runs,
		"trading_analysis_dispatches": runs, "trading_analysis_run_keys": keys,
	} {
		if got := a.count(t, `SELECT count(*) FROM `+table); got != want {
			t.Fatalf("%s has %d rows, want %d", table, got, want)
		}
	}
}

func (a analysisRig) finish(t *testing.T, id int64, status string) {
	t.Helper()
	code, retryable := "NULL", "NULL"
	if status == "FAILED" {
		code, retryable = "'RETRY_EXHAUSTED'", "false"
	}
	a.exec(t, `UPDATE trading_analysis_runs SET status=$2,progress_stage='TERMINAL',completed_at=created_at,
failure_code=`+code+`,failure_retryable=`+retryable+` WHERE id=$1`, id, status)
}

func replaced(t *testing.T, text, old, new string) []byte {
	t.Helper()
	if !strings.Contains(text, old) {
		t.Fatal("fixture no longer has", old)
	}
	return []byte(strings.Replace(text, old, new, 1))
}

func TestAnalysisAdmissionStoresOneRunWithItsDispatchAndKey(t *testing.T) {
	a := newAnalysisRig(t)
	run := a.mustAdmit(t, a.command("first"))

	if run.ID != firstAnalysisRunID || run.BookID != a.book || run.RevisionID != a.revision ||
		run.Status != "PENDING" || run.ProgressStage != "QUEUED" || run.AnalysisConfigHash != analysisConfigHash ||
		run.CompletedAt != nil || run.Failure != nil || !run.CreatedAt.Equal(run.UpdatedAt) {
		t.Fatalf("%+v", run)
	}
	if !strings.Contains(string(run.VersionSet), `"versionSetHash":"`+analysisVersionHash+`"`) {
		t.Fatal("pinned version set", string(run.VersionSet))
	}
	a.mustStore(t, 1, 1)

	// The key is the JCS SHA-256 of these four strings.
	logical := sha256.Sum256([]byte(`{"analysisConfigHash":"` + analysisConfigHash +
		`","analyticsVersionSetHash":"` + analysisVersionHash + `","ledgerRevisionId":"` + a.revision +
		`","ownerScope":"` + strconv.FormatInt(owner, 10) + `"}`))
	var exact bool
	if err := a.pool.QueryRow(a.ctx, `
SELECT r.logical_key=$2 AND r.analytics_version_set_hash=$3 AND r.publish_as_latest AND r.version=0
  AND r.preparation_deadline_at=r.created_at+make_interval(secs=>$4) AND r.retry_of_run_id IS NULL
  AND r.import_session_id=s.id AND r.session_deletion_generation=s.deletion_generation
  AND r.book_deletion_generation=b.deletion_generation
  AND r.ledger_content_hash=v.ledger_content_hash AND r.reconciliation_manifest_hash=v.reconciliation_manifest_hash
  AND r.quality_status=v.quality_report_json->>'qualityStatus'
  AND d.status='PENDING' AND d.next_attempt_at=r.created_at AND k.run_id=r.id AND k.request_key='first'
FROM trading_analysis_runs r
JOIN trading_ledger_revisions v ON v.id=r.ledger_revision_id
JOIN trading_import_sessions s ON s.id=v.import_session_id
JOIN trading_books b ON b.id=r.trading_book_id
JOIN trading_analysis_dispatches d ON d.run_id=r.id
JOIN trading_analysis_run_keys k ON k.owner_member_id=r.owner_member_id
WHERE r.id=$1`, run.ID, hex.EncodeToString(logical[:]), analysisVersionHash, analysisTimeout.Seconds()).
		Scan(&exact); err != nil || !exact {
		t.Fatalf("stored admission differs: %t, %v", exact, err)
	}
}

func TestAnalysisAdmissionReplaysTheKeyAndRefusesAnotherRequest(t *testing.T) {
	a := newAnalysisRig(t)
	first := a.command("key")
	run := a.mustAdmit(t, first)

	yes, no := true, false
	stated := first
	stated.VersionSet, stated.PublishAsLatest = approvedVersionSet(t), &yes
	omitted := first
	omitted.AnalysisConfig = replaced(t, analysisConfigJSON, `"timezoneDatabaseVersion":"2025a",`, "")
	// The same instants in another notation are the same request.
	respelled := first
	respelled.AnalysisConfig = replaced(t, string(replaced(t, analysisConfigJSON,
		`"2025-01-01T00:00:00Z"`, `"2025-01-01T09:00:00+09:00"`)),
		`"2025-02-01T00:00:00Z"`, `"2025-02-01T00:00:00.000Z"`)
	for name, cmd := range map[string]analysis.Command{
		"same": first, "stated": stated, "tzdb omitted": omitted, "respelled": respelled,
	} {
		if got := a.mustAdmit(t, cmd); !reflect.DeepEqual(got, run) {
			t.Fatalf("%s replay changed the Run: %+v", name, got)
		}
	}

	for name, change := range map[string]func(*analysis.Command){
		"threshold": func(c *analysis.Command) {
			c.AnalysisConfig = replaced(t, analysisConfigJSON, `"exposurePairs":2`, `"exposurePairs":3`)
		},
		"tzdb": func(c *analysis.Command) {
			c.AnalysisConfig = replaced(t, analysisConfigJSON, `"2025a"`, `"2024a"`)
		},
		"publish": func(c *analysis.Command) { c.PublishAsLatest = &no },
		"version set": func(c *analysis.Command) {
			c.VersionSet = replaced(t, string(approvedVersionSet(t)), "sha256:1111", "sha256:2222")
		},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := first
			change(&cmd)
			a.mustRefuse(t, cmd, analysis.ErrPayloadConflict)
		})
	}

	// Ownership is settled before the key, so another Revision is looked up first.
	absent := first
	absent.RevisionID = "00000000-0000-4000-8000-000000000001"
	a.mustRefuse(t, absent, analysis.ErrNotFound)

	// A failed Run stays the answer of its key.
	a.finish(t, run.ID, "FAILED")
	failed := a.mustAdmit(t, first)
	if failed.ID != run.ID || failed.Status != "FAILED" || failed.Failure == nil ||
		failed.Failure.Code != "RETRY_EXHAUSTED" || failed.CompletedAt == nil {
		t.Fatalf("%+v", failed)
	}
	a.mustStore(t, 1, 1)
}

func TestAnalysisAdmissionJoinsTheLiveRunAndStartsAnotherAfterAFailure(t *testing.T) {
	a := newAnalysisRig(t)
	no := false
	first := a.mustAdmit(t, a.command("one"))
	if got := a.mustAdmit(t, a.command("two")); got.ID != first.ID {
		t.Fatalf("a new key started another Run: %+v", got)
	}
	latestOff := a.command("three")
	latestOff.PublishAsLatest = &no
	a.mustRefuse(t, latestOff, analysis.ErrStateConflict)
	a.mustStore(t, 1, 2)

	a.installMigrations(t, "analysis/0012_result_storage.sql", "analysis/0015_result_pairs.sql")
	a.finish(t, first.ID, "COMPLETED")
	a.storeResultHeader(t, first.ID, 71, "PUBLISHED")
	if got := a.mustAdmit(t, a.command("four")); got.ID != first.ID || got.Status != "COMPLETED" {
		t.Fatalf("a completed analysis was not reused: %+v", got)
	}
	a.mustRefuse(t, latestOff, analysis.ErrStateConflict)

	a.exec(t, `UPDATE trading_analysis_runs SET status='FAILED',failure_code='INPUT_HASH_MISMATCH',
failure_retryable=false WHERE id=$1`, first.ID)
	second := a.mustAdmit(t, a.command("five"))
	if second.ID == first.ID || second.Status != "PENDING" {
		t.Fatalf("%+v", second)
	}
	if got := a.mustAdmit(t, a.command("one")); got.ID != first.ID || got.Status != "FAILED" {
		t.Fatalf("the first key moved to the retry: %+v", got)
	}

	// Another intent is allowed once no Run is in progress, and each retry names the latest failure.
	a.finish(t, second.ID, "FAILED")
	latestOff.Key = "six"
	third := a.mustAdmit(t, latestOff)
	a.mustStore(t, 3, 5)
	for run, previous := range map[int64]int64{second.ID: first.ID, third.ID: second.ID} {
		var retryOf int64
		if err := a.pool.QueryRow(a.ctx, `SELECT retry_of_run_id FROM trading_analysis_runs WHERE id=$1`, run).
			Scan(&retryOf); err != nil || retryOf != previous {
			t.Fatal("retryOf", run, retryOf, previous, err)
		}
	}
}

func TestAnalysisAdmissionAppliesTheConditionsOfANewRun(t *testing.T) {
	a := newAnalysisRig(t)
	cmd := a.command("new")
	cmd.VersionSet = replaced(t, string(approvedVersionSet(t)), "sha256:1111", "sha256:2222")
	a.mustRefuse(t, cmd, analysis.ErrVersionUnavailable)

	cmd = a.command("new")
	cmd.AnalysisConfig = replaced(t, analysisConfigJSON, `"2025a"`, `"2024a"`)
	a.mustRefuse(t, cmd, analysis.ErrInvalidConfig)
	cmd.AnalysisConfig = replaced(t, analysisConfigJSON, `"2025-01-01T00:00:00Z"`, `"2025-03-01T00:00:00Z"`)
	a.mustRefuse(t, cmd, analysis.ErrInvalidConfig)

	// Damaged published rows stand in for Revisions without a complete V2 input.
	for _, table := range []string{"trading_ledger_revisions", "trading_ledger_analytics_supplement"} {
		a.ddl(t, `ALTER TABLE `+table+` DISABLE TRIGGER USER`)
	}
	a.ddl(t, `CREATE TABLE kept_supplement AS SELECT * FROM trading_ledger_analytics_supplement`)
	a.ddl(t, `CREATE TABLE kept_revision AS SELECT id,section_digests_json,counts_json FROM trading_ledger_revisions`)
	restore := []string{
		`UPDATE trading_ledger_revisions r SET section_digests_json=k.section_digests_json,counts_json=k.counts_json,
result_schema_version='TRADING_NORMALIZATION_RESULT_V2',
result_hash_specification_version='TRADING_NORMALIZATION_RESULT_HASH_V2' FROM kept_revision k WHERE k.id=r.id`,
		`INSERT INTO trading_ledger_analytics_supplement SELECT * FROM kept_supplement ON CONFLICT DO NOTHING`,
	}
	for name, damage := range map[string]string{
		"V1 pair": `UPDATE trading_ledger_revisions SET result_schema_version='TRADING_NORMALIZATION_RESULT_V1',
result_hash_specification_version='TRADING_NORMALIZATION_RESULT_HASH_V1'`,
		"crossed pair": `UPDATE trading_ledger_revisions
SET result_hash_specification_version='TRADING_NORMALIZATION_RESULT_HASH_V1'`,
		"no supplement section": `UPDATE trading_ledger_revisions SET section_digests_json='[]'`,
		"supplement row missing": `DELETE FROM trading_ledger_analytics_supplement
WHERE review_unit_id=(SELECT max(review_unit_id) FROM trading_ledger_analytics_supplement)`,
	} {
		t.Run(name, func(t *testing.T) {
			a.exec(t, damage)
			a.mustRefuse(t, a.command("new"), analysis.ErrInputUnavailable)
			for _, statement := range restore {
				a.ddl(t, statement)
			}
		})
	}
	a.mustStore(t, 0, 0)

	// A V2 Revision without Review Units has no supplement rows and is analysed.
	a.exec(t, `DELETE FROM trading_ledger_analytics_supplement`)
	a.exec(t, `UPDATE trading_ledger_revisions SET counts_json=jsonb_set(counts_json,'{reviewUnitCount}','0')`)
	run := a.mustAdmit(t, a.command("new"))

	// An admitted key is answered without the new conditions being applied again.
	a.exec(t, `UPDATE trading_ledger_revisions SET section_digests_json='[]'`)
	if got := a.mustAdmit(t, a.command("new")); got.ID != run.ID {
		t.Fatalf("%+v", got)
	}
}

func TestAnalysisAdmissionHidesForeignAndBlockedRevisions(t *testing.T) {
	a := newAnalysisRig(t)
	run := a.mustAdmit(t, a.command("admitted"))

	for name, revision := range map[string]string{
		"absent": "00000000-0000-4000-8000-000000000001", "not a UUID": "ledger-v1",
		"another spelling": strings.ToUpper(a.revision),
	} {
		cmd := a.command("other")
		cmd.RevisionID = revision
		if _, err := a.admit(a.ctx, cmd); !errors.Is(err, analysis.ErrNotFound) {
			t.Error(name, err)
		}
	}
	foreign := a.command("other")
	foreign.OwnerID = owner + 1
	a.mustRefuse(t, foreign, analysis.ErrNotFound)

	var account int64
	if err := a.pool.QueryRow(a.ctx, `SELECT account_id FROM trading_books WHERE id=$1`, a.book).
		Scan(&account); err != nil {
		t.Fatal(err)
	}
	tombstone := func(kind string, id int64) [2]string {
		return [2]string{
			`INSERT INTO trading_deleted_resources VALUES(` + strconv.FormatInt(owner, 10) + `,'` + kind + `',` +
				strconv.FormatInt(id, 10) + `,1)`,
			`DELETE FROM trading_deleted_resources WHERE target_type='` + kind + `'`,
		}
	}
	a.ddl(t, `ALTER TABLE trading_deleted_resources DROP CONSTRAINT IF EXISTS trading_deleted_resources_deletion_request_id_fkey`)
	for name, change := range map[string][2]string{
		"account deletion pending": {`UPDATE trading_accounts SET status='DELETION_PENDING'`,
			`UPDATE trading_accounts SET status='ACTIVE'`},
		"account archived": {`UPDATE trading_accounts SET status='ARCHIVED'`,
			`UPDATE trading_accounts SET status='ACTIVE'`},
		"book deletion pending": {`UPDATE trading_books SET status='DELETION_PENDING'`,
			`UPDATE trading_books SET status='ACTIVE'`},
		"book archived": {`UPDATE trading_books SET status='ARCHIVED'`,
			`UPDATE trading_books SET status='ACTIVE'`},
		"session deletion pending": {`UPDATE trading_import_sessions SET deletion_pending=true`,
			`UPDATE trading_import_sessions SET deletion_pending=false`},
		"account tombstone": tombstone("TRADING_ACCOUNT", account),
		"book tombstone":    tombstone("TRADING_BOOK", a.book),
		"session tombstone": tombstone("TRADING_IMPORT_SESSION", a.session),
	} {
		t.Run(name, func(t *testing.T) {
			a.exec(t, change[0])
			a.mustRefuse(t, a.command("other"), analysis.ErrDeleted)
			a.mustRefuse(t, a.command("admitted"), analysis.ErrDeleted)
			a.exec(t, change[1])
		})
	}

	a.exec(t, `UPDATE auth_member_access SET allowed=false WHERE member_id=$1`, owner)
	a.mustRefuse(t, a.command("admitted"), analysis.ErrAuthorityDenied)
	a.exec(t, `UPDATE auth_member_access SET allowed=true,revision=2 WHERE member_id=$1`, owner)
	a.mustRefuse(t, a.command("admitted"), analysis.ErrAuthorityUnavailable)
	a.exec(t, `UPDATE auth_member_access SET revision=1 WHERE member_id=$1`, owner)
	a.mustStore(t, 1, 1)

	// Only the original files being removed raises the generation and keeps the same analysis.
	a.exec(t, `UPDATE trading_import_sessions SET deletion_generation=deletion_generation+1 WHERE id=$1`, a.session)
	for _, key := range []string{"admitted", "after"} {
		if got := a.mustAdmit(t, a.command(key)); got.ID != run.ID {
			t.Fatalf("%s: %+v", key, got)
		}
	}
	a.mustStore(t, 1, 2)
}

// heldBy starts a transaction on the second pool that holds a lock, and returns its backend.
func (a analysisRig) heldBy(t *testing.T, query string, args ...any) (pgx.Tx, int32) {
	t.Helper()
	tx, err := a.other.Begin(a.ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(ctx)
	})
	if _, err := tx.Exec(a.ctx, query, args...); err != nil {
		t.Fatal(err)
	}
	var pid int32
	if err := tx.QueryRow(a.ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	return tx, pid
}

// mustQueue waits until the given number of backends wait behind the holder, directly or in a chain.
func (a analysisRig) mustQueue(t *testing.T, holder int32, waiters int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var queued int
		if err := a.other.QueryRow(a.ctx, `
WITH RECURSIVE waiting(pid) AS (
    SELECT pid FROM pg_stat_activity WHERE $1::int = ANY(pg_blocking_pids(pid))
    UNION
    SELECT s.pid FROM pg_stat_activity s JOIN waiting w ON w.pid = ANY(pg_blocking_pids(s.pid))
)
SELECT count(*) FROM waiting`, holder).Scan(&queued); err != nil {
			t.Fatal(err)
		}
		if queued == waiters {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d backends wait, want %d", queued, waiters)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

type admitted struct {
	run analysis.Run
	err error
}

func (a analysisRig) start(cmd analysis.Command) <-chan admitted {
	done := make(chan admitted, 1)
	go func() {
		run, err := a.admit(a.ctx, cmd)
		done <- admitted{run, err}
	}()
	return done
}

func TestConcurrentAnalysisAdmissionsKeepOneRun(t *testing.T) {
	for name, keys := range map[string][]string{
		"different keys": {"a", "b", "c"},
		"one key":        {"a", "a", "a"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAnalysisRig(t)
			barrier, holder := a.heldBy(t, `SELECT 1 FROM trading_account_controls
WHERE account_id=(SELECT account_id FROM trading_books WHERE id=$1) FOR UPDATE`, a.book)
			results := make([]<-chan admitted, len(keys))
			for i, key := range keys {
				results[i] = a.start(a.command(key))
			}
			a.mustQueue(t, holder, len(keys))
			if err := barrier.Commit(a.ctx); err != nil {
				t.Fatal(err)
			}

			var id int64
			for _, result := range results {
				got := <-result
				if got.err != nil || got.run.ID == 0 || id != 0 && got.run.ID != id {
					t.Fatalf("concurrent admission: %+v", got)
				}
				id = got.run.ID
			}
			distinct := map[string]bool{}
			for _, key := range keys {
				distinct[key] = true
			}
			a.mustStore(t, 1, len(distinct))
		})
	}
}

func TestAnalysisAdmissionCommitUnknownIsRecoveredWithTheSameKey(t *testing.T) {
	for name, mode := range map[string]int32{
		"commit not sent":      testpostgres.CommitNotSent,
		"commit response lost": testpostgres.CommitResponseHidden,
	} {
		t.Run(name, func(t *testing.T) {
			a := newAnalysisRig(t)
			var wire *testpostgres.CommitWire
			var armed *testpostgres.CommitFaultConn
			settings := a.pool.Config()
			settings.ConnConfig.Tracer = importQueryStart(func(data pgx.TraceQueryStartData) {
				if data.SQL == "commit" && armed == nil {
					armed = wire.Arm(mode, nil)
				}
			})
			wire = testpostgres.OpenCommitWire(t, a.ctx, settings)
			runner, err := database.NewRunner(wire.Pool, database.Options{
				CleanupTimeout: 3 * time.Second, ObserveCleanup: func(error) {},
			})
			if err != nil {
				t.Fatal(err)
			}
			faulty := a.resultRig
			faulty.pool = wire.Pool

			run, err := a.admission(t, faulty, runner)(a.ctx, a.command("key"))
			if !errors.Is(err, analysis.ErrOutcomeUnknown) || !errors.Is(err, database.ErrCommitUnknown) ||
				!reflect.DeepEqual(run, analysis.Run{}) || armed == nil || !armed.Triggered() {
				t.Fatalf("lost commit: %+v %v", run, err)
			}
			committed := mode == testpostgres.CommitResponseHidden
			want, id := 0, firstAnalysisRunID+1
			if committed {
				want, id = 1, firstAnalysisRunID
			}
			// The server may still be ending the transaction of the broken connection.
			deadline := time.Now().Add(5 * time.Second)
			for a.count(t, `SELECT count(*) FROM trading_analysis_runs`) != want && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			a.mustStore(t, want, want)

			if got := a.mustAdmit(t, a.command("key")); got.ID != id {
				t.Fatalf("recovered Run %d, want %d", got.ID, id)
			}
			a.mustStore(t, 1, 1)
		})
	}
}
