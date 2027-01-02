package importcreate_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

const uploadMainStorageID = "ab09a781-098b-427a-a023-ec9064129001"

func newUploadMainFixture(t *testing.T, h *harness, identity *importHTTPIdentity, root string) importMainFixture {
	t.Helper()
	f := newImportMainFixture(t, h, identity)
	delete(f.values, importPinDirectory)
	delete(f.values, "TRADING_REVIEW_IMPORT_PIN_PREPARE_TIMEOUT")
	delete(f.values, "TRADING_REVIEW_IMPORT_PIN_APPROVAL_FILE")
	delete(f.values, "TRADING_REVIEW_IMPORT_PIN_EXPECTED_RELEASE_SHA256")
	delete(f.settings, "importCreateEnabled")
	delete(f.settings, "importCreateSettings")
	caller := f.settings["callers"].([]any)[0].(map[string]any)
	delete(caller, "createImportAllowed")
	caller["uploadArtifactAllowed"] = true
	f.settings["importArtifactUploadEnabled"] = true

	for _, name := range []string{"objects", "go-upload-staging", "go-upload-discard", "go-upload-locks"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "go-upload-storage-id"), []byte(uploadMainStorageID), 0o600); err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(t.TempDir(), "wrapping-key")
	if err := os.WriteFile(keyFile, bytes.Repeat([]byte{7}, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	f.settings["importArtifactUploadSettings"] = map[string]any{
		"root": root, "storageId": uploadMainStorageID, "keyFile": keyFile, "keyVersion": "fixture-key", "candidateTTL": "1m",
	}
	return f
}

func TestImportArtifactUploadMainRejectsInvalidStartup(t *testing.T) {
	h := admissionSetup(t)
	_, cmd := uploadFixture(t, h)
	identity := newImportHTTPIdentityAt(t, time.Now, nil)
	token := identity.sign(importAudience, importUploadScope)
	for _, scenario := range []string{"disabled", "grant-without-route", "settings-without-route", "wrong-caller",
		"bad-root-identity", "unprepared-root", "missing-key", "bad-key-size", "short-ttl", "missing-member-function"} {
		t.Run(scenario, func(t *testing.T) {
			f := newUploadMainFixture(t, h, identity, t.TempDir())
			caller := f.settings["callers"].([]any)[0].(map[string]any)
			upload := f.settings["importArtifactUploadSettings"].(map[string]any)
			switch scenario {
			case "disabled", "grant-without-route", "settings-without-route":
				f.settings["importArtifactUploadEnabled"] = false
				f.settings["metadataEnabled"], caller["readAllowed"] = true, true
				delete(f.settings, "snowflakeNode")
				delete(f.settings, "snowflakeTimeout")
				if scenario != "settings-without-route" {
					delete(f.settings, "importArtifactUploadSettings")
				}
				if scenario != "grant-without-route" {
					delete(caller, "uploadArtifactAllowed")
				}
				if scenario == "disabled" {
					base, _, _, _ := startImportMain(t, f.lookup(t))
					r := sessionRequest(t, base, cmd.SessionID+"/artifacts", http.MethodPost, token, nil)
					sessionResponseAt(t, f.client, r, http.StatusNotFound, "RESOURCE_NOT_FOUND")
					return
				}
			case "wrong-caller":
				caller["id"] = "gateway"
			case "bad-root-identity":
				upload["storageId"] = "bb09a781-098b-427a-a023-ec9064129001"
			case "unprepared-root":
				upload["root"] = t.TempDir()
			case "missing-key":
				upload["keyFile"] = upload["keyFile"].(string) + ".absent"
			case "bad-key-size":
				if err := os.WriteFile(upload["keyFile"].(string), []byte("invalid length"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "short-ttl":
				upload["candidateTTL"] = f.settings["requestTimeout"]
			case "missing-member-function":
				if _, err := h.pool.Exec(h.ctx, `DROP FUNCTION lock_trading_import_upload_member(bigint,bigint)`); err != nil {
					t.Fatal(err)
				}
			}

			log := importMainLog{listening: make(chan string, 1), draining: make(chan struct{})}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			if code := bootstrap.Main(ctx, config.API, f.lookup(t), log); code != 1 || len(log.listening) != 0 {
				t.Fatal("invalid upload setup reached the listener")
			}
			if scenario == "unprepared-root" {
				entries, err := os.ReadDir(upload["root"].(string))
				if err != nil || len(entries) != 0 {
					t.Fatal("Main modified an unprepared root", err)
				}
			}
		})
	}
	if identity.calls.Load() != 0 {
		t.Fatal("disabled or failing startup reached request authority")
	}
	assertNoRawCandidate(t, h)
}

func TestImportArtifactUploadMainPersistsDuringDrain(t *testing.T) {
	h := admissionSetup(t)
	options, cmd := uploadFixture(t, h)
	postgres.InstallMigration(t, h.ctx, h.pool, "platform/0001_snowflake_nodes.sql")
	if _, err := h.pool.Exec(h.ctx, `INSERT INTO trading_review_snowflake_nodes VALUES (37,-1,0)`); err != nil {
		t.Fatal("Snowflake fixture setup failed", err)
	}

	entered, release := make(chan struct{}), make(chan struct{})
	identity := newImportHTTPIdentityAt(t, time.Now, func(ctx context.Context, call int32) {
		if call == 1 {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
	})
	f := newUploadMainFixture(t, h, identity, options.Root)
	f.settings["metadataEnabled"] = true
	f.settings["callers"].([]any)[0].(map[string]any)["readAllowed"] = true
	base, cancel, done, draining := startImportMain(t, f.lookup(t))
	if err := os.Remove(f.settings["importArtifactUploadSettings"].(map[string]any)["keyFile"].(string)); err != nil {
		t.Fatal("startup did not release the key file", err)
	}

	body, media := uploadMultipart(t, uploadMetadata(cmd), fixtureCSV, "file", "metadata")
	token := identity.sign(importAudience, importUploadScope)
	r := sessionRequest(t, base, cmd.SessionID+"/artifacts", http.MethodPost, token, bytes.NewReader(body))
	r.Header.Set("Content-Type", media)
	r.Header.Set("Idempotency-Key", cmd.Key)
	type uploadResponse struct {
		status int
		id     string
	}
	responses := make(chan uploadResponse, 1)
	go func() {
		response, err := f.client.Do(r)
		if err != nil {
			responses <- uploadResponse{}
			return
		}
		defer response.Body.Close()
		var artifact struct{ ID string }
		_ = json.NewDecoder(response.Body).Decode(&artifact)
		responses <- uploadResponse{status: response.StatusCode, id: artifact.ID}
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("upload did not reach Main's authority")
	}

	metadata := newImportRequest(t, base, identity.sign("refinvest:trading-review:owner-query:v1", "trading-review:owner:read"), "unused", "")
	metadata.Method = http.MethodGet
	metadata.URL.Path = "/internal/trading-review/v1/books/" + cmd.BookID
	busy, err := f.client.Do(metadata)
	if err != nil {
		t.Fatal(err)
	}
	busy.Body.Close()
	if busy.StatusCode != http.StatusServiceUnavailable || identity.calls.Load() != 1 {
		t.Fatal("metadata bypassed the shared upload admission slot")
	}

	cancel()
	select {
	case <-draining:
	case <-time.After(3 * time.Second):
		t.Fatal("Go Main did not enter drain")
	}
	select {
	case <-done:
		t.Fatal("Go Main stopped while the upload was in flight")
	default:
	}
	close(release)
	got := <-responses
	id, err := strconv.ParseInt(got.id, 10, 64)
	if err != nil || got.status != http.StatusCreated || (id>>12)&1023 != 37 {
		t.Fatalf("expected the admitted upload to finish with a Snowflake ID during drain, got status %d", got.status)
	}
	if code := <-done; code != 0 {
		t.Fatal("Go Main failed to join", code)
	}

	var wrapped []byte
	var version string
	if err := h.pool.QueryRow(h.ctx, `SELECT wrapped_dek, key_version FROM trading_source_artifacts WHERE id=$1`, id).Scan(&wrapped, &version); err != nil {
		t.Fatal("upload descriptor missing", err)
	}
	dek, err := options.UnwrapDEK(h.ctx, id, version, wrapped)
	defer clear(dek)
	if err != nil || len(dek) != 32 {
		t.Fatal("stored key envelope is incompatible with the Core AES-GCM layout")
	}
	assertNoRawCandidate(t, h)
	assertObjectCount(t, options.Root, 1)
}
