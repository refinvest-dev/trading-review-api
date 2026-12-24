package importcreate_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/preparation"
	analysisprep "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/rawlocal"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/granttoken"
)

// D8 unit U2: the single-read grants of the two bound input files. The acceptance criteria are AIW-A09 to
// AIW-A13 of the design.

// The same bytes as the normalization grant secret of the grant rig: the two routes must stay apart even then.
var sharedGrantSecret = bytes.Repeat([]byte{6}, 32)

const inputAttempt = "attempt-1"

type inputGrantRig struct {
	preparationRig
	preparation *analysisprep.Preparation
	settings    bootstrap.AnalysisInputGrantSettings
	inputs      *analysisprep.Grants
	bound       contract.Input
	content     map[string][]byte
}

// grantsOn binds the Run and composes the grants the way bootstrap does.
func grantsOn(t *testing.T, r preparationRig, runID int64) inputGrantRig {
	t.Helper()
	r.installMigrations(t, "analysis/0008_input_grants.sql")

	g := inputGrantRig{preparationRig: r, preparation: r.composed(t, 0)}
	g.bound = g.mustBind(t, g.preparation, runID)
	g.content = g.mustHoldPair(t, g.bound)
	g.sent(t, runID, inputAttempt)

	secretFile := filepath.Join(t.TempDir(), "input.secret")
	if err := os.WriteFile(secretFile, sharedGrantSecret, 0o600); err != nil {
		t.Fatal(err)
	}
	g.settings = bootstrap.AnalysisInputGrantSettings{
		Root: r.root, KeyFile: r.keyFile, KeyVersion: "input-v1", SecretFile: secretFile,
		BaseURL: "https://trading.internal", MaxConcurrent: 2, DownloadTimeout: 10 * time.Second,
	}
	g.inputs = g.compose(t, g.settings)

	return g
}

// sent records the committed intent of a create the way the submission stage does, so that grants of the
// attempt can be issued.
func (g inputGrantRig) sent(t *testing.T, runID int64, attempt string) {
	t.Helper()
	g.exec(t, `UPDATE trading_analysis_dispatches SET status='CREATE_UNKNOWN',compute_key='key-'||run_id,
attempt_token=$2,max_payload_bytes=1,result_schema_version='schema',result_hash_specification_version='hash',
retry_policy_version='policy',create_started_at=clock_timestamp() WHERE run_id=$1`, runID, attempt)
}

func (g inputGrantRig) mustRestore(t *testing.T) {
	t.Helper()
	result, err := g.preparation.Restore(g.ctx, g.bound.RunID)
	if err != nil || result.State != contract.Bound {
		t.Fatalf("restore = %+v, %v", result, err)
	}
}

func newInputGrantRig(t *testing.T) inputGrantRig {
	t.Helper()
	r := newPreparationRig(t)

	return grantsOn(t, r, r.admitted(t, "key", "2025-02-01").ID)
}

func (g inputGrantRig) compose(t *testing.T, settings bootstrap.AnalysisInputGrantSettings) *analysisprep.Grants {
	t.Helper()
	grants, err := bootstrap.NewAnalysisInputGrants(g.pool, g.runner, settings)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(grants.Close)

	return grants
}

func (g inputGrantRig) request() inputgrant.IssueCommand {
	return inputgrant.IssueCommand{RunID: g.bound.RunID, AttemptToken: inputAttempt}
}

func (g inputGrantRig) issueInputs(t *testing.T) inputgrant.Grants {
	t.Helper()
	grants, err := g.inputs.Issue(g.ctx, g.request())
	if err != nil {
		t.Fatal("issue:", err)
	}

	return grants
}

func (g inputGrantRig) grantRows(t *testing.T) (all, consumed int) {
	t.Helper()
	if err := g.pool.QueryRow(g.ctx, `SELECT count(*),count(consumed_at) FROM trading_analysis_input_grants`).
		Scan(&all, &consumed); err != nil {
		t.Fatal(err)
	}

	return all, consumed
}

func getGrant(t *testing.T, handler http.Handler, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(method, path, nil))

	return response
}

func grantPath(t *testing.T, accessURI string) string {
	t.Helper()
	uri, err := url.Parse(accessURI)
	if err != nil {
		t.Fatal(err)
	}

	return uri.Path
}

func grantToken(accessURI string) string { return accessURI[strings.LastIndex(accessURI, "/")+1:] }

func grantTokenHash(accessURI string) string {
	sum := sha256.Sum256([]byte(grantToken(accessURI)))
	return hex.EncodeToString(sum[:])
}

func (g inputGrantRig) get(t *testing.T, grant inputgrant.Grant) *httptest.ResponseRecorder {
	t.Helper()

	return getGrant(t, g.inputs.Redemption, http.MethodGet, grantPath(t, grant.AccessURI))
}

func (g inputGrantRig) mustDeliver(t *testing.T, grant inputgrant.Grant, role string) {
	t.Helper()
	response := g.get(t, grant)
	want := g.content[role]
	if response.Code != http.StatusOK || !bytes.Equal(response.Body.Bytes(), want) {
		t.Fatalf("%s: redemption = %d with %d bytes", role, response.Code, response.Body.Len())
	}
	header := response.Header()
	if header.Get("Content-Type") != grant.MediaType || header.Get("Content-Encoding") != "" ||
		header.Get("Content-Length") != strconv.Itoa(len(want)) || header.Get("Cache-Control") != "no-store" ||
		header.Get("Location") != "" {
		t.Fatal(role, "headers", header)
	}
}

func (g inputGrantRig) mustNotDeliver(t *testing.T, name string, grant inputgrant.Grant) {
	t.Helper()
	response := g.get(t, grant)
	if response.Code != http.StatusNotFound || response.Body.String() != `{"code":"RESOURCE_NOT_FOUND"}` ||
		response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%s: redemption = %d %q", name, response.Code, response.Body.String())
	}
}

func (g inputGrantRig) mustNotIssue(t *testing.T, name string, command inputgrant.IssueCommand, want error) {
	t.Helper()
	before, _ := g.grantRows(t)
	grants, err := g.inputs.Issue(g.ctx, command)
	if !errors.Is(err, want) || grants != (inputgrant.Grants{}) {
		t.Fatalf("%s: issue = %v, want %v", name, err, want)
	}
	if after, _ := g.grantRows(t); after != before {
		t.Fatal(name, "left rows", after-before)
	}
}

// AIW-A09: a grant answers once with the decrypted bytes, and only its hash is stored.
func TestAnalysisInputGrantDeliversEachFileOnce(t *testing.T) {
	g := newInputGrantRig(t)
	issued := time.Now()
	grants := g.issueInputs(t)

	for role, pair := range map[string]struct {
		grant    inputgrant.Grant
		artifact string
	}{
		ledgerFile:   {grants.LedgerRevisionContent, g.bound.LedgerRevisionContent.CoreReferenceID},
		manifestFile: {grants.ReconciliationManifest, g.bound.ReconciliationManifest.CoreReferenceID},
	} {
		grant := pair.grant
		sum := sha256.Sum256(g.content[role])
		if grant.CoreReferenceID != pair.artifact || grant.SHA256 != hex.EncodeToString(sum[:]) ||
			grant.ByteSize != int64(len(g.content[role])) || grant.MediaType == "" ||
			!strings.HasPrefix(grant.AccessURI, "https://trading.internal"+inputgrant.RedemptionPath) {
			t.Fatalf("%s: %+v", role, grant)
		}
		var stored, attempt string
		var generation int64
		var expires, created time.Time
		if err := g.pool.QueryRow(g.ctx, `SELECT token_hash,attempt_token,deletion_generation,expires_at,created_at
FROM trading_analysis_input_grants WHERE role=$1`, role).Scan(&stored, &attempt, &generation, &expires, &created); err != nil {
			t.Fatal(err)
		}
		if stored != grantTokenHash(grant.AccessURI) || attempt != inputAttempt || generation != 0 ||
			!expires.Equal(grants.ExpiresAt) || expires.Sub(created) != 4*time.Minute+30*time.Second ||
			expires.After(issued.Add(5*time.Minute)) {
			t.Fatal(role, "row", attempt, generation, created, expires)
		}
		if n := g.count(t, `SELECT count(*) FROM trading_analysis_input_grants g
WHERE to_jsonb(g)::text LIKE '%`+grantToken(grant.AccessURI)[:20]+`%'`); n != 0 {
			t.Fatal(role, "the token is stored")
		}
		// The stored file is the ciphertext; the response is its plaintext.
		onDisk := g.onDisk(t)[filePath(g.bound, role)]
		if len(onDisk) == 0 || bytes.Contains(onDisk, g.content[role][:32]) {
			t.Fatal(role, "stored file")
		}

		g.mustDeliver(t, grant, role)
		g.mustNotDeliver(t, role+" again", grant)
	}
	if all, consumed := g.grantRows(t); all != 2 || consumed != 2 {
		t.Fatal("rows", all, consumed)
	}

	// Issuing again for the same attempt leaves the earlier pair usable: a create sent before may hold it.
	first, second := g.issueInputs(t), g.issueInputs(t)
	g.mustDeliver(t, first.LedgerRevisionContent, ledgerFile)
	g.mustDeliver(t, second.LedgerRevisionContent, ledgerFile)
	g.mustDeliver(t, first.ReconciliationManifest, manifestFile)

	// Eight concurrent redemptions of one token give one file.
	contested := g.issueInputs(t).LedgerRevisionContent
	path := grantPath(t, contested.AccessURI)
	var wait sync.WaitGroup
	results := make(chan *httptest.ResponseRecorder, 8)
	for range 8 {
		wait.Go(func() {
			response := httptest.NewRecorder()
			g.inputs.Redemption.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
			results <- response
		})
	}
	wait.Wait()
	close(results)
	served, refused := 0, 0
	for response := range results {
		switch {
		case response.Code == http.StatusOK && bytes.Equal(response.Body.Bytes(), g.content[ledgerFile]):
			served++
		case response.Code == http.StatusNotFound:
			refused++
		default:
			t.Fatal("concurrent redemption", response.Code)
		}
	}
	if served != 1 || refused != 7 {
		t.Fatal("served", served, "refused", refused)
	}

	// A Run whose job was created still renews the grants of its input.
	g.exec(t, `UPDATE trading_analysis_runs SET status='RUNNING',progress_stage='DISPATCHING' WHERE id=$1`, g.bound.RunID)
	g.mustDeliver(t, g.issueInputs(t).ReconciliationManifest, manifestFile)
}

// AIW-A10: every condition of a grant is checked again when it is redeemed, and a refusal does not consume it.
// The current attempt token has no stored value before the submission unit, so it is not one of them.
func TestAnalysisInputGrantRechecksEveryCondition(t *testing.T) {
	g := newInputGrantRig(t)
	owned := strconv.FormatInt(owner, 10)
	var account int64
	if err := g.pool.QueryRow(g.ctx, `SELECT account_id FROM trading_books WHERE id=$1`, g.book).Scan(&account); err != nil {
		t.Fatal(err)
	}

	// $1 of a statement is the target; a case that changes the grant row targets its token hash.
	type change struct {
		apply, revert string
		target        func(inputgrant.Grant) any
		// issueRefused is false for a change of one grant row, which a new grant does not carry.
		issueRefused error
	}
	id := func(value any) func(inputgrant.Grant) any { return func(inputgrant.Grant) any { return value } }
	row := func(grant inputgrant.Grant) any { return grantTokenHash(grant.AccessURI) }
	tombstone := func(kind string, target any) change {
		return change{
			apply: `INSERT INTO trading_deleted_resources(owner_member_id,target_type,target_id,deletion_request_id)
VALUES(` + owned + `,'` + kind + `',$1,1)`,
			revert:       `DELETE FROM trading_deleted_resources WHERE target_type='` + kind + `' AND target_id=$1`,
			target:       id(target),
			issueRefused: inputgrant.ErrNotIssuable,
		}
	}
	run := func(apply, revert string) change {
		return change{apply, revert, id(g.bound.RunID), inputgrant.ErrNotIssuable}
	}
	dispatch := func(apply, revert string) change {
		return change{
			`UPDATE trading_analysis_dispatches SET ` + apply + ` WHERE run_id=$1`,
			`UPDATE trading_analysis_dispatches SET ` + revert + ` WHERE run_id=$1`,
			id(g.bound.RunID), inputgrant.ErrNotIssuable,
		}
	}
	const reopen = `UPDATE trading_analysis_runs SET status='PENDING',progress_stage='QUEUED',completed_at=NULL,
failure_code=NULL,failure_retryable=NULL WHERE id=$1`
	parent := func(table, value, restore string, target any) change {
		return change{
			`UPDATE ` + table + ` SET ` + value + ` WHERE id=$1`,
			`UPDATE ` + table + ` SET ` + restore + ` WHERE id=$1`,
			id(target), inputgrant.ErrNotIssuable,
		}
	}
	grantRow := func(apply, revert string) change {
		const where = ` WHERE token_hash=$1`
		return change{
			`UPDATE trading_analysis_input_grants SET ` + apply + where,
			`UPDATE trading_analysis_input_grants SET ` + revert + where,
			row, nil,
		}
	}

	for name, tc := range map[string]change{
		"run failed": run(`UPDATE trading_analysis_runs SET status='FAILED',progress_stage='TERMINAL',
completed_at=created_at,failure_code='RETRY_EXHAUSTED',failure_retryable=false WHERE id=$1`, reopen),
		"run completed": run(`UPDATE trading_analysis_runs SET status='COMPLETED',progress_stage='TERMINAL',
completed_at=created_at WHERE id=$1`, reopen),
		"run pins another manifest": run(
			`UPDATE trading_analysis_runs SET reconciliation_manifest_hash=repeat('c',64) WHERE id=$1`,
			`UPDATE trading_analysis_runs SET reconciliation_manifest_hash=(SELECT reconciliation_manifest_hash
FROM trading_ledger_revisions WHERE id=ledger_revision_id) WHERE id=$1`),
		// The current attempt of the Dispatch and its send fence (AIW-A10, D8-5).
		"another attempt": dispatch(`attempt_token='attempt-2'`, `attempt_token='`+inputAttempt+`'`),
		"no send fence": dispatch(`status='SUBMIT_READY',create_started_at=NULL`,
			`status='CREATE_UNKNOWN',create_started_at=clock_timestamp()`),
		"dispatch obsolete":   dispatch(`status='OBSOLETE'`, `status='CREATE_UNKNOWN'`),
		"deletion generation": grantRow(`deletion_generation=1`, `deletion_generation=0`),
		"role":                grantRow(`role='reconciliationManifest'`, `role='ledgerRevisionContent'`),
		"hash":                grantRow(`sha256=repeat('b',64)`, `sha256='`+g.bound.LedgerRevisionContent.SHA256+`'`),
		"expired": grantRow(`created_at=created_at-interval '10 minutes',expires_at=expires_at-interval '10 minutes'`,
			`created_at=created_at+interval '10 minutes',expires_at=expires_at+interval '10 minutes'`),
		"account archived":         parent("trading_accounts", `status='ARCHIVED'`, `status='ACTIVE'`, account),
		"account deletion pending": parent("trading_accounts", `status='DELETION_PENDING'`, `status='ACTIVE'`, account),
		"account tombstone":        tombstone("TRADING_ACCOUNT", account),
		"book archived":            parent("trading_books", `status='ARCHIVED'`, `status='ACTIVE'`, g.book),
		"book deletion pending":    parent("trading_books", `status='DELETION_PENDING'`, `status='ACTIVE'`, g.book),
		"book tombstone":           tombstone("TRADING_BOOK", g.book),
		"session not accepted":     parent("trading_import_sessions", `status='VALIDATING'`, `status='ACCEPTED'`, g.session),
		"session deletion pending": parent("trading_import_sessions", `deletion_pending=TRUE`, `deletion_pending=FALSE`, g.session),
		"session tombstone":        tombstone("TRADING_IMPORT_SESSION", g.session),
	} {
		t.Run(name, func(t *testing.T) {
			grant := g.issueInputs(t).LedgerRevisionContent
			g.exec(t, tc.apply, tc.target(grant))
			g.mustNotDeliver(t, name, grant)
			if tc.issueRefused != nil {
				g.mustNotIssue(t, name, g.request(), tc.issueRefused)
			}
			g.exec(t, tc.revert, tc.target(grant))
			g.mustDeliver(t, grant, ledgerFile)
		})
	}

	// The row of the file no longer describes the bytes the grant names.
	grant := g.issueInputs(t).LedgerRevisionContent
	g.exec(t, `UPDATE trading_analysis_input_files SET sha256=repeat('b',64) WHERE role=$1`, ledgerFile)
	g.mustNotDeliver(t, "file hash", grant)
	g.mustNotIssue(t, "file hash", g.request(), inputgrant.ErrInputMissing)
	g.exec(t, `UPDATE trading_analysis_input_files SET sha256=$2 WHERE role=$1`,
		ledgerFile, g.bound.LedgerRevisionContent.SHA256)
	g.mustDeliver(t, grant, ledgerFile)
}

// What is not a grant of this route, and what a Worker may not ask for, is refused without a row or a use.
func TestAnalysisInputGrantRefusesOtherRequests(t *testing.T) {
	g := newInputGrantRig(t)

	for name, tc := range map[string]struct {
		change func(*inputgrant.IssueCommand)
		want   error
	}{
		"no Run":              {func(c *inputgrant.IssueCommand) { c.RunID = 0 }, inputgrant.ErrInvalidArgument},
		"unknown Run":         {func(c *inputgrant.IssueCommand) { c.RunID++ }, inputgrant.ErrNotIssuable},
		"no attempt":          {func(c *inputgrant.IssueCommand) { c.AttemptToken = "" }, inputgrant.ErrInvalidArgument},
		"long attempt":        {func(c *inputgrant.IssueCommand) { c.AttemptToken = strings.Repeat("a", 129) }, inputgrant.ErrInvalidArgument},
		"negative generation": {func(c *inputgrant.IssueCommand) { c.DeletionGeneration = -1 }, inputgrant.ErrInvalidArgument},
		"blocked generation":  {func(c *inputgrant.IssueCommand) { c.DeletionGeneration = 1 }, inputgrant.ErrNotIssuable},
	} {
		command := g.request()
		tc.change(&command)
		g.mustNotIssue(t, name, command, tc.want)
	}
	unbound := g.admitted(t, "unbound", "2025-03-01")
	g.sent(t, unbound.ID, inputAttempt)
	g.mustNotIssue(t, "unbound Run", inputgrant.IssueCommand{RunID: unbound.ID, AttemptToken: inputAttempt},
		inputgrant.ErrNotIssuable)

	grant := g.issueInputs(t).LedgerRevisionContent
	path := grantPath(t, grant.AccessURI)
	forged := path[:len(path)-2] + map[bool]string{true: "AA", false: "BB"}[!strings.HasSuffix(path, "AA")]
	for name, request := range map[string]struct{ method, path string }{
		"forged signature": {http.MethodGet, forged},
		"query":            {http.MethodGet, path + "?download=1"},
		"trailing segment": {http.MethodGet, path + "/x"},
		"no token":         {http.MethodGet, inputgrant.RedemptionPath},
		"head":             {http.MethodHead, path},
		"post":             {http.MethodPost, path},
	} {
		response := getGrant(t, g.inputs.Redemption, request.method, request.path)
		if response.Code != http.StatusNotFound || response.Header().Get("Location") != "" {
			t.Fatal(name, response.Code)
		}
	}
	g.mustDeliver(t, grant, ledgerFile)

	// A lost file, another size or another header stops issuance; restoring the files of the Run mends it.
	ledger := filepath.Join(g.root, filepath.FromSlash(filePath(g.bound, ledgerFile)))
	for name, damage := range map[string]func([]byte) []byte{
		"removed":      nil,
		"truncated":    func(b []byte) []byte { return b[:len(b)-1] },
		"other header": func(b []byte) []byte { b[0] = 'X'; return b },
	} {
		content, err := os.ReadFile(ledger)
		if err != nil {
			t.Fatal(err)
		}
		if damage == nil {
			err = os.Remove(ledger)
		} else {
			err = os.WriteFile(ledger, damage(content), 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
		g.mustNotIssue(t, name, g.request(), inputgrant.ErrInputMissing)
		g.mustRestore(t)
		g.mustDeliver(t, g.issueInputs(t).LedgerRevisionContent, ledgerFile)
	}

	// Content of the same size is only verified when it is read. The use is not given back.
	damaged := g.issueInputs(t).LedgerRevisionContent
	content, err := os.ReadFile(ledger)
	if err != nil {
		t.Fatal(err)
	}
	content[len(content)-1] ^= 1
	if err := os.WriteFile(ledger, content, 0o600); err != nil {
		t.Fatal(err)
	}
	response := g.get(t, damaged)
	if response.Code != http.StatusServiceUnavailable ||
		response.Body.String() != `{"code":"TEMPORARY_DEPENDENCY_FAILURE"}` {
		t.Fatal("damaged file", response.Code, response.Body.String())
	}
	g.mustRestore(t)
	g.mustNotDeliver(t, "used after a failed read", damaged)
	g.mustDeliver(t, g.issueInputs(t).LedgerRevisionContent, ledgerFile)
}

// AIW-A11: deleting only the original files blocks neither issuance nor redemption.
func TestAnalysisInputGrantOutlivesARawOnlyDeletion(t *testing.T) {
	r := newPreparationDeletionRig(t)
	g := grantsOn(t, r, r.admitted(t, "key", "2025-02-01").ID)
	grants := g.issueInputs(t)

	admit, err := recorddeletion.NewRawArtifact(g.pool, g.runner, lockFixtureMember(g.resultRig))
	if err != nil {
		t.Fatal(err)
	}
	generation := func() (value int64, pending bool) {
		if err := g.pool.QueryRow(g.ctx, `SELECT deletion_generation,deletion_pending FROM trading_import_sessions
WHERE id=$1`, g.session).Scan(&value, &pending); err != nil {
			t.Fatal(err)
		}
		return value, pending
	}
	before, _ := generation()
	if _, err := admit(g.ctx, rawDeleteCommand(), 1, rawDeleteRequestID); err != nil {
		t.Fatal("admit Raw-only deletion:", err)
	}
	if after, pending := generation(); after == before || pending {
		t.Fatal("not a raw-only deletion", before, after, pending)
	}

	g.mustDeliver(t, grants.LedgerRevisionContent, ledgerFile)
	g.mustDeliver(t, grants.ReconciliationManifest, manifestFile)
	g.mustDeliver(t, g.issueInputs(t).LedgerRevisionContent, ledgerFile)
}

// AIW-A11: once the admission of a Session, Book or Account deletion committed, nothing is redeemed or issued,
// also for a caller that was already waiting for it.
func TestAnalysisInputGrantStopsAtADeletionAdmission(t *testing.T) {
	for name, scope := range scopeDeletions() {
		t.Run(name, func(t *testing.T) {
			r := newPreparationDeletionRig(t)
			erase := scope.admit(t, r.analysisRig)
			g := grantsOn(t, r, r.admitted(t, "key", "2025-02-01").ID)
			grants := g.issueInputs(t)

			holder, release := g.pauseAfterInsert(t, scope.pauseOn)
			deletion := start(erase)
			g.mustQueue(t, holder, 1)
			redeemed := make(chan *httptest.ResponseRecorder, 1)
			path := grantPath(t, grants.LedgerRevisionContent.AccessURI)
			go func() {
				response := httptest.NewRecorder()
				g.inputs.Redemption.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
				redeemed <- response
			}()
			g.mustQueue(t, holder, 2)
			issued := make(chan error, 1)
			go func() {
				_, err := g.inputs.Issue(g.ctx, g.request())
				issued <- err
			}()
			g.mustQueue(t, holder, 3)
			release()

			g.mustHaveCounted(t, <-deletion)
			if response := <-redeemed; response.Code != http.StatusNotFound {
				t.Fatal("redeemed against a committed deletion", response.Code)
			}
			if err := <-issued; !errors.Is(err, inputgrant.ErrNotIssuable) {
				t.Fatal("issued against a committed deletion", err)
			}
			g.mustNotDeliver(t, "after the deletion", grants.ReconciliationManifest)
			g.mustNotIssue(t, "after the deletion", g.request(), inputgrant.ErrNotIssuable)
			if all, consumed := g.grantRows(t); all != 2 || consumed != 0 {
				t.Fatal("rows", all, consumed)
			}
		})
	}
}

// AIW-A13: a token of one grant route is nothing on the other, even when both are configured with one secret.
func TestAnalysisAndNormalizationGrantsStayOnTheirRoutes(t *testing.T) {
	normalization := newGrantRig(t)
	g := newInputGrantRig(t)
	raw := normalization.issue(t)
	input := g.issueInputs(t).LedgerRevisionContent

	cross := getGrant(t, g.inputs.Redemption, http.MethodGet, inputgrant.RedemptionPath+grantToken(raw.AccessURI))
	if cross.Code != http.StatusNotFound {
		t.Fatal("normalization token on the analysis route", cross.Code)
	}
	cross = getGrant(t, normalization.grants.Redemption, http.MethodGet, artifactgrant.RedemptionPath+grantToken(input.AccessURI))
	if cross.Code != http.StatusNotFound {
		t.Fatal("analysis token on the normalization route", cross.Code)
	}

	// The keys differ, so the refusal does not rest on the two tables: the signature does not verify.
	for path, secretFor := range map[string]string{
		artifactgrant.RedemptionPath: input.AccessURI, inputgrant.RedemptionPath: raw.AccessURI,
	} {
		signer, err := granttoken.New(sharedGrantSecret, "https://trading.internal", path)
		if err != nil {
			t.Fatal(err)
		}
		_, verified := signer.VerifiedHash(grantToken(secretFor))
		if verified != (path == inputgrant.RedemptionPath) {
			t.Fatal("verification with the configured secret", path, verified)
		}
	}

	normalization.mustServe(t, raw)
	g.mustDeliver(t, input, ledgerFile)
}

// capturedLog keeps everything the process writes.
type capturedLog struct {
	mu        sync.Mutex
	all       bytes.Buffer
	listening chan string
}

func (l *capturedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	l.all.Write(p)
	l.mu.Unlock()

	var event struct{ Msg, Address string }
	if json.Unmarshal(p, &event) == nil && event.Msg == "listening" {
		l.listening <- event.Address
	}

	return len(p), nil
}

func (l *capturedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.all.String()
}

// Set to the src directory of a Compute checkout to fetch both files with its own input reader.
const computeSourceEnvironment = "TRADING_REVIEW_TEST_COMPUTE_SRC"

const computeReader = `
import json, sys
sys.path.insert(0, sys.argv[1])
from refinvest.adapters.analytics.artifacts import download_inputs
from refinvest.application.analytics_input import AnalyticsInputFailure

document = json.load(sys.stdin)

def fetch():
    return download_inputs(document["request"], document["grants"], (document["host"],), lambda: False, 512 << 20)

fetch()
try:
    fetch()
except AnalyticsInputFailure as failure:
    print("read both once, then", failure, failure.retryable)
`

// AIW-A12 and AIW-A13 on the process Main composes, over TLS: the headers, no redirect, both route flags and a
// log without tokens, URLs or paths.
func TestAnalysisInputGrantsThroughTheAPIProcess(t *testing.T) {
	g := newInputGrantRig(t)
	identity := newImportHTTPIdentityAt(t, time.Now, nil)
	f := newImportMainFixture(t, g.harness, identity)
	for _, name := range []string{"importCreateEnabled", "importCreateSettings", "snowflakeNode", "snowflakeTimeout"} {
		delete(f.settings, name)
	}
	caller := f.settings["callers"].([]any)[0].(map[string]any)
	delete(caller, "createImportAllowed")
	caller["readAllowed"] = true
	f.settings["metadataEnabled"] = true

	// Both grant routes share the secret file.
	_, unwrap := testWrapping(t)
	wrap, _ := testWrapping(t)
	rawRoot := t.TempDir()
	raw, err := rawlocal.Open(rawRoot, 1, wrap, unwrap, func(error) {})
	if err != nil {
		t.Fatal(err)
	}
	storageID := raw.StorageID()
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	f.settings["normalizationArtifactGrantsEnabled"] = true
	f.settings["normalizationArtifactGrantSettings"] = map[string]any{
		"root": rawRoot, "storageId": storageID, "keyFile": g.keyFile, "keyVersion": "k1",
		"secretFile": g.settings.SecretFile, "baseURL": "https://trading.internal", "maxConcurrent": 1,
		"downloadTimeout": "10s",
	}
	f.settings["analysisInputGrantsEnabled"] = true
	f.settings["analysisInputGrantSettings"] = map[string]any{
		"root": g.root, "keyFile": g.keyFile, "keyVersion": "input-v1", "secretFile": g.settings.SecretFile,
		"baseURL": "https://trading.internal", "maxConcurrent": 2, "downloadTimeout": "10s",
	}
	f.values["TRADING_REVIEW_LOG_LEVEL"] = "DEBUG"

	log := &capturedLog{listening: make(chan string, 1)}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan int, 1)
	lookup := f.lookup(t)
	go func() { done <- bootstrap.Main(ctx, config.API, lookup, log) }()
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		select {
		case code := <-done:
			if code != 0 {
				t.Error("Main returned", code)
			}
		case <-time.After(10 * time.Second):
			t.Error("Main did not exit")
		}
	}
	defer stop()
	var address string
	select {
	case address = <-log.listening:
	case code := <-done:
		stopped = true
		t.Fatal("Main exited before listening", code, log.String())
	case <-time.After(10 * time.Second):
		t.Fatal("Main did not listen")
	}

	// The issuing side is another composition, as a Worker is, with the address Compute would use.
	settings := g.settings
	settings.BaseURL = "https://" + address
	issuer := g
	issuer.inputs = g.compose(t, settings)

	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: identity.options.AuthorityRootCAs,
		MinVersion: tls.VersionTLS12}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(uri string) (*http.Response, []byte) {
		t.Helper()
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, uri, nil)
		if err != nil {
			t.Fatal(err)
		}
		// A client that offers compression still gets the identity bytes.
		request.Header.Set("Accept-Encoding", "gzip")
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response, body
	}
	var tokens []string
	issue := func() inputgrant.Grants {
		t.Helper()
		grants := issuer.issueInputs(t)
		tokens = append(tokens, grantToken(grants.LedgerRevisionContent.AccessURI),
			grantToken(grants.ReconciliationManifest.AccessURI))
		return grants
	}

	grants := issue()
	for role, grant := range map[string]inputgrant.Grant{
		ledgerFile: grants.LedgerRevisionContent, manifestFile: grants.ReconciliationManifest,
	} {
		response, body := get(grant.AccessURI)
		if response.StatusCode != http.StatusOK || !bytes.Equal(body, g.content[role]) ||
			response.Header.Get("Content-Type") != grant.MediaType || response.Header.Get("Content-Encoding") != "" ||
			response.ContentLength != grant.ByteSize || response.Header.Get("Cache-Control") != "no-store" ||
			response.Uncompressed {
			t.Fatal(role, response.StatusCode, len(body), response.Header)
		}
		if response, _ = get(grant.AccessURI); response.StatusCode != http.StatusNotFound {
			t.Fatal(role, "second read", response.StatusCode)
		}
	}

	// Each token is refused on the other route of the same process and stays usable on its own.
	cross := issue().LedgerRevisionContent
	signer, err := granttoken.New(sharedGrantSecret, "https://"+address, artifactgrant.RedemptionPath)
	if err != nil {
		t.Fatal(err)
	}
	_, rawURI, err := signer.Issue()
	if err != nil {
		t.Fatal(err)
	}
	tokens = append(tokens, grantToken(rawURI))
	for name, uri := range map[string]string{
		"analysis token on the normalization route": "https://" + address + artifactgrant.RedemptionPath + grantToken(cross.AccessURI),
		"normalization token on the analysis route": "https://" + address + inputgrant.RedemptionPath + grantToken(rawURI),
		"unclean path": "https://" + address + inputgrant.RedemptionPath + "/" + grantToken(cross.AccessURI),
	} {
		if response, _ := get(uri); response.StatusCode != http.StatusNotFound || response.Header.Get("Location") != "" {
			t.Fatal(name, response.StatusCode)
		}
	}
	if response, _ := get(cross.AccessURI); response.StatusCode != http.StatusOK {
		t.Fatal("own route after the refusals", response.StatusCode)
	}

	// A file damaged after issuance fails the read.
	damaged := issue().LedgerRevisionContent
	stored := filepath.Join(g.root, filepath.FromSlash(filePath(g.bound, ledgerFile)))
	content, err := os.ReadFile(stored)
	if err != nil {
		t.Fatal(err)
	}
	content[len(content)-1] ^= 1
	if err := os.WriteFile(stored, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if response, _ := get(damaged.AccessURI); response.StatusCode != http.StatusServiceUnavailable {
		t.Fatal("damaged file", response.StatusCode)
	}
	g.mustRestore(t)

	if source := os.Getenv(computeSourceEnvironment); source != "" {
		fetchWithCompute(t, source, address, identity.tlsCertificate.Certificate[0], g.bound, issue())
	} else {
		t.Log("Compute input reader not run: " + computeSourceEnvironment + " is not set")
	}

	stop()
	written := log.String()
	if !strings.Contains(written, `"listening"`) {
		t.Fatal("log not captured")
	}
	forbidden := []string{"analysis-input-grants", "artifact-grants", "https://", g.root,
		filepath.ToSlash(g.root), g.settings.SecretFile, g.keyFile, g.revision}
	for _, token := range tokens {
		part, signature, _ := strings.Cut(token, ".")
		forbidden = append(forbidden, part, signature)
	}
	for _, value := range forbidden {
		escaped, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(written, value) || strings.Contains(written, string(escaped[1:len(escaped)-1])) {
			t.Fatalf("the log contains %q:\n%s", value, written)
		}
	}
}

// fetchWithCompute runs the input reader of Compute against the running API, trusting its certificate.
func fetchWithCompute(t *testing.T, source, address string, certificate []byte, bound contract.Input,
	grants inputgrant.Grants,
) {
	t.Helper()
	trusted := filepath.Join(t.TempDir(), "api.pem")
	if err := os.WriteFile(trusted, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate}), 0o600); err != nil {
		t.Fatal(err)
	}
	reference := func(grant inputgrant.Grant) map[string]any {
		return map[string]any{"mediaType": grant.MediaType, "byteSize": grant.ByteSize, "sha256": grant.SHA256}
	}
	access := func(grant inputgrant.Grant) map[string]any {
		return map[string]any{"accessUri": grant.AccessURI, "expiresAt": grants.ExpiresAt.Format(time.RFC3339Nano)}
	}
	document, err := json.Marshal(map[string]any{
		"host": address,
		"request": map[string]any{
			"ledgerRevisionContent":  reference(grants.LedgerRevisionContent),
			"reconciliationManifest": reference(grants.ReconciliationManifest),
		},
		"grants": map[string]any{
			"ledgerRevisionContent":  access(grants.LedgerRevisionContent),
			"reconciliationManifest": access(grants.ReconciliationManifest),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	python := exec.CommandContext(t.Context(), "python", "-B", "-c", computeReader, source)
	python.Env = append(os.Environ(), "SSL_CERT_FILE="+trusted, "NO_PROXY=127.0.0.1", "PYTHONDONTWRITEBYTECODE=1")
	python.Stdin = bytes.NewReader(document)
	python.Dir = t.TempDir()
	output, err := python.CombinedOutput()
	if err != nil || strings.TrimSpace(string(output)) != "read both once, then INPUT_REFERENCE_EXPIRED True" {
		t.Fatalf("Compute input reader: %v\n%s", err, output)
	}
	if bound.LedgerRevisionContent.SHA256 != grants.LedgerRevisionContent.SHA256 {
		t.Fatal("grant of another file")
	}
}
