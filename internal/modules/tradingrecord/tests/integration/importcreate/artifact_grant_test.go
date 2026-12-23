package importcreate_test

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/rawlocal"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/rawartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization"
)

// Core V3 columns of the grant table.
const artifactGrantSchema = `
CREATE TABLE trading_artifact_read_grants (
    token_hash char(64) PRIMARY KEY,
    artifact_id bigint NOT NULL REFERENCES trading_source_artifacts(id),
    logical_job_id uuid NOT NULL,
    session_id bigint NOT NULL REFERENCES trading_import_sessions(id),
    artifact_role varchar(30) NOT NULL,
    raw_sha256 char(64) NOT NULL,
    attempt_token uuid NOT NULL,
    deletion_generation bigint NOT NULL,
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    created_at timestamptz NOT NULL
);`

type grantRig struct {
	validateRig
	grants  normalization.Grants
	command artifactgrant.IssueCommand
	payload []byte
	root    string
	key     string
}

func testWrapping(t *testing.T) (
	func(context.Context, int64, []byte) (string, []byte, error),
	func(context.Context, int64, string, []byte) ([]byte, error),
) {
	t.Helper()
	block, err := aes.NewCipher(bytes.Repeat([]byte{5}, 32))
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	wrap := func(_ context.Context, id int64, dek []byte) (string, []byte, error) {
		nonce := make([]byte, gcm.NonceSize())
		if _, err := rand.Read(nonce); err != nil {
			return "", nil, err
		}
		return "k1", gcm.Seal(nonce, nonce, dek, []byte(strconv.FormatInt(id, 10))), nil
	}
	unwrap := func(_ context.Context, id int64, _ string, wrapped []byte) ([]byte, error) {
		return gcm.Open(nil, wrapped[:gcm.NonceSize()], wrapped[gcm.NonceSize():], []byte(strconv.FormatInt(id, 10)))
	}
	return wrap, unwrap
}

// newGrantRig admits a validation and replaces the trade artifact with real ciphertext from the upload store.
func newGrantRig(t *testing.T) grantRig {
	t.Helper()
	return newGrantRigAdmitting(t, normalizationrun.ResultPinV1)
}

func newGrantRigAdmitting(t *testing.T, pin normalizationrun.ResultPin) grantRig {
	t.Helper()
	r := grantRig{validateRig: newValidateRigAdmitting(t, pin, bothArtifacts...), root: t.TempDir(), payload: []byte("time,quantity\n2026-01-01,1\n")}
	if _, err := r.pool.Exec(r.ctx, artifactGrantSchema); err != nil {
		t.Fatal("prepare isolated grant schema:", err)
	}

	wrap, unwrap := testWrapping(t)
	writer, err := rawlocal.Open(r.root, 1, wrap, unwrap, func(error) {})
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()

	digest := sha256.Sum256(r.payload)
	content := rawartifact.Content{Role: rawartifact.TradeHistoryRole, ContentType: "text/csv", DialectCandidate: "AUTO",
		ByteSize: int64(len(r.payload)), SHA256: hex.EncodeToString(digest[:])}
	session := ident.SessionID(r.session)
	candidate, err := writer.Reserve(r.ctx, session, content.Role, func(context.Context, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	object, err := writer.Prepare(r.ctx, storage.RawCandidate{ObjectKey: candidate, SessionID: session, ArtifactID: tradeArtifactID, Content: content},
		bytes.NewReader(r.payload))
	if err != nil {
		t.Fatal(err)
	}
	r.key = object.Key
	r.exec(t, `UPDATE trading_source_artifacts SET object_key=$2,wrapped_dek=$3,key_version=$4,byte_size=$5,content_sha256=$6 WHERE id=$1`,
		tradeArtifactID, object.Key, object.WrappedDEK, object.KeyVersion, content.ByteSize, content.SHA256)

	// The second role gets its own ciphertext so a Worker can obtain both grants of a dispatch.
	position := content
	position.Role = rawartifact.PositionHistoryRole
	second, err := writer.Reserve(r.ctx, session, position.Role, func(context.Context, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	other, err := writer.Prepare(r.ctx, storage.RawCandidate{ObjectKey: second, SessionID: session, ArtifactID: tradeArtifactID + 1,
		Content: position}, bytes.NewReader(r.payload))
	if err != nil {
		t.Fatal(err)
	}
	r.exec(t, `UPDATE trading_source_artifacts SET object_key=$2,wrapped_dek=$3,key_version=$4,byte_size=$5,content_sha256=$6 WHERE id=$1`,
		tradeArtifactID+1, other.Key, other.WrappedDEK, other.KeyVersion, position.ByteSize, position.SHA256)

	if _, err := r.validate(r.ctx, r.validateRig.command("validate-grant")); err != nil {
		t.Fatal(err)
	}

	r.grants, err = normalization.NewGrants(r.pool, r.runner, normalization.GrantOptions{
		Root: r.root, StorageID: writer.StorageID(), MaxConcurrent: 2, UnwrapDEK: unwrap,
		TokenSecret: bytes.Repeat([]byte{6}, 32), BaseURL: "https://trading.internal", RequestTimeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.grants.Close() })

	r.command = artifactgrant.IssueCommand{SessionID: r.session, Artifact: artifactgrant.Artifact{
		ID: tradeArtifactID, Role: content.Role, SHA256: content.SHA256, ByteSize: content.ByteSize, ContentType: content.ContentType,
	}}
	if err := r.pool.QueryRow(r.ctx, `
SELECT d.id::text,r.attempt_token::text,r.deletion_generation
FROM trading_normalization_dispatches d JOIN trading_normalization_runs r ON r.id=d.run_id`).
		Scan(&r.command.DispatchID, &r.command.AttemptToken, &r.command.DeletionGeneration); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r grantRig) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	tag, err := r.pool.Exec(r.ctx, query, args...)
	if err != nil || tag.RowsAffected() == 0 {
		t.Fatal("fixture change failed:", query, err)
	}
}

func (r grantRig) issue(t *testing.T) artifactgrant.Grant {
	t.Helper()
	grant, err := r.grants.Issue(r.ctx, r.command)
	if err != nil {
		t.Fatal("issue:", err)
	}
	return grant
}

func (r grantRig) redeem(t *testing.T, grant artifactgrant.Grant) *httptest.ResponseRecorder {
	t.Helper()
	uri, err := url.Parse(grant.AccessURI)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	r.grants.Redemption.ServeHTTP(response, httptest.NewRequest(http.MethodGet, uri.Path, nil))
	return response
}

func (r grantRig) mustServe(t *testing.T, grant artifactgrant.Grant) {
	t.Helper()
	response := r.redeem(t, grant)
	if response.Code != http.StatusOK || !bytes.Equal(response.Body.Bytes(), r.payload) {
		t.Fatalf("redemption = %d with %d bytes", response.Code, response.Body.Len())
	}
}

func (r grantRig) mustRefuse(t *testing.T, name string, grant artifactgrant.Grant) {
	t.Helper()
	response := r.redeem(t, grant)
	if response.Code != http.StatusNotFound || bytes.Contains(response.Body.Bytes(), r.payload) {
		t.Fatalf("%s: redemption = %d", name, response.Code)
	}
}

func TestArtifactGrantServesTheUploadedBytesOnce(t *testing.T) {
	r := newGrantRig(t)

	grant := r.issue(t)
	if until := time.Until(grant.ExpiresAt); until <= 4*time.Minute || until > 5*time.Minute {
		t.Fatal("unexpected grant lifetime", until)
	}
	r.mustServe(t, grant)
	r.mustRefuse(t, "second use", grant)

	var hash string
	var consumed bool
	if err := r.pool.QueryRow(r.ctx, `SELECT token_hash,consumed_at IS NOT NULL FROM trading_artifact_read_grants`).Scan(&hash, &consumed); err != nil {
		t.Fatal(err)
	}
	token := grant.AccessURI[strings.LastIndex(grant.AccessURI, "/")+1:]
	digest := sha256.Sum256([]byte(token))
	if hash != hex.EncodeToString(digest[:]) || !consumed {
		t.Fatal("the stored grant is not the consumed hash of the token")
	}
}

func TestArtifactGrantLetsOnlyOneConcurrentRedemptionSucceed(t *testing.T) {
	r := newGrantRig(t)
	grant := r.issue(t)

	codes := make([]int, 8)
	start := make(chan struct{})
	var wait sync.WaitGroup
	for i := range codes {
		wait.Add(1)
		go func() {
			defer wait.Done()
			<-start
			codes[i] = r.redeem(t, grant).Code
		}()
	}
	close(start)
	wait.Wait()

	served := 0
	for _, code := range codes {
		switch code {
		case http.StatusOK:
			served++
		case http.StatusNotFound:
		default:
			t.Fatal("unexpected status", code)
		}
	}
	if served != 1 {
		t.Fatal("concurrent redemptions served", served)
	}
}

func TestArtifactGrantRechecksEveryConditionAtRedemption(t *testing.T) {
	r := newGrantRig(t)
	grant := r.issue(t)

	// Each change is reverted. The final success also shows that a refusal does not consume the grant.
	for name, change := range map[string][2]string{
		"account deleting":       {`UPDATE trading_accounts SET status='DELETION_PENDING'`, `UPDATE trading_accounts SET status='ACTIVE'`},
		"book deleting":          {`UPDATE trading_books SET status='DELETION_PENDING'`, `UPDATE trading_books SET status='ACTIVE'`},
		"session deleting":       {`UPDATE trading_import_sessions SET deletion_pending=true`, `UPDATE trading_import_sessions SET deletion_pending=false`},
		"session not validating": {`UPDATE trading_import_sessions SET status='PROCESSING_FAILED'`, `UPDATE trading_import_sessions SET status='VALIDATING'`},
		"new session generation": {`UPDATE trading_import_sessions SET deletion_generation=deletion_generation+1`, `UPDATE trading_import_sessions SET deletion_generation=deletion_generation-1`},
		"new attempt": {`UPDATE trading_normalization_runs SET attempt_token='00000000-0000-4000-8000-000000000000'`,
			`UPDATE trading_normalization_runs SET attempt_token='` + r.command.AttemptToken + `'`},
		"run obsolete":   {`UPDATE trading_normalization_runs SET status='OBSOLETE'`, `UPDATE trading_normalization_runs SET status='DISPATCH_PENDING'`},
		"raw deleting":   {`UPDATE trading_source_artifacts SET retention_status='DELETION_PENDING' WHERE id=800`, `UPDATE trading_source_artifacts SET retention_status='ACTIVE' WHERE id=800`},
		"raw expired":    {`UPDATE trading_source_artifacts SET raw_expires_at=now()-interval '1 second' WHERE id=800`, `UPDATE trading_source_artifacts SET raw_expires_at=now()+interval '1 day' WHERE id=800`},
		"grant expired":  {`UPDATE trading_artifact_read_grants SET expires_at=expires_at-interval '1 hour'`, `UPDATE trading_artifact_read_grants SET expires_at=expires_at+interval '1 hour'`},
		"other raw hash": {`UPDATE trading_artifact_read_grants SET raw_sha256=repeat('0',64)`, `UPDATE trading_artifact_read_grants SET raw_sha256='` + r.command.Artifact.SHA256 + `'`},
		"other role":     {`UPDATE trading_artifact_read_grants SET artifact_role='POSITION_HISTORY'`, `UPDATE trading_artifact_read_grants SET artifact_role='TRADE_HISTORY'`},
	} {
		r.exec(t, change[0])
		r.mustRefuse(t, name, grant)
		r.exec(t, change[1])
	}

	r.mustServe(t, grant)
}

func TestArtifactGrantIsRefusedAfterARawOnlyDelete(t *testing.T) {
	r := newGrantRig(t)
	deleteRaw := r.withRawDelete(t)
	grant := r.issue(t)

	if _, err := deleteRaw(r.ctx, rawDeleteCommand(), 1, rawDeleteRequestID); err != nil {
		t.Fatal(err)
	}

	r.mustRefuse(t, "raw-only delete", grant)
	if _, err := r.grants.Issue(r.ctx, r.command); !errors.Is(err, artifactgrant.ErrNotIssuable) {
		t.Fatal("issued after the delete:", err)
	}
}

func TestArtifactGrantIssueRefusalsLeaveNoRow(t *testing.T) {
	r := newGrantRig(t)
	refused := func(name string, want error, change func(*artifactgrant.IssueCommand)) {
		t.Helper()
		command := r.command
		change(&command)
		if grant, err := r.grants.Issue(r.ctx, command); !errors.Is(err, want) || grant.AccessURI != "" {
			t.Fatalf("%s: %v", name, err)
		}
		if got := r.count(t, "trading_artifact_read_grants"); got != 0 {
			t.Fatalf("%s left %d rows", name, got)
		}
	}
	keep := func(*artifactgrant.IssueCommand) {}
	unknown := "00000000-0000-4000-8000-000000000000"

	refused("other dispatch", artifactgrant.ErrNotIssuable, func(c *artifactgrant.IssueCommand) { c.DispatchID = unknown })
	refused("other attempt", artifactgrant.ErrNotIssuable, func(c *artifactgrant.IssueCommand) { c.AttemptToken = unknown })
	refused("other generation", artifactgrant.ErrNotIssuable, func(c *artifactgrant.IssueCommand) { c.DeletionGeneration++ })
	refused("other role", artifactgrant.ErrIdentityConflict, func(c *artifactgrant.IssueCommand) { c.Artifact.Role = "POSITION_HISTORY" })
	refused("other hash", artifactgrant.ErrIdentityConflict, func(c *artifactgrant.IssueCommand) { c.Artifact.SHA256 = strings.Repeat("0", 64) })

	path := filepath.Join(r.root, filepath.FromSlash(r.key))
	if err := os.Rename(path, path+".aside"); err != nil {
		t.Fatal(err)
	}
	refused("object missing before expiry", artifactgrant.ErrSourceMissing, keep)
	if err := os.Rename(path+".aside", path); err != nil {
		t.Fatal(err)
	}

	r.exec(t, `UPDATE trading_source_artifacts SET raw_expires_at=now()-interval '1 second' WHERE id=800`)
	refused("expired", artifactgrant.ErrSourceExpired, keep)
}

func TestArtifactGrantIssueWaitsForADeletionThatHoldsTheParents(t *testing.T) {
	r := newGrantRig(t)

	deletion, err := r.other.Begin(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer deletion.Rollback(context.Background())
	var schema string
	if err := r.pool.QueryRow(r.ctx, `SELECT current_schema()`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	if _, err := deletion.Exec(r.ctx, `UPDATE "`+schema+`".trading_books SET status='DELETION_PENDING'`); err != nil {
		t.Fatal(err)
	}

	result := make(chan error, 1)
	go func() {
		_, err := r.grants.Issue(r.ctx, r.command)
		result <- err
	}()
	select {
	case err := <-result:
		t.Fatal("issued or failed without waiting for the deletion:", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := deletion.Commit(r.ctx); err != nil {
		t.Fatal(err)
	}

	if err := <-result; !errors.Is(err, artifactgrant.ErrNotIssuable) {
		t.Fatal("issue after the committed deletion:", err)
	}
	if got := r.count(t, "trading_artifact_read_grants"); got != 0 {
		t.Fatal("a grant survived the deletion", got)
	}
}
