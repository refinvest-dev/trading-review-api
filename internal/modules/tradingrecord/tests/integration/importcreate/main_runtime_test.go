package importcreate_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

const importPinDirectory = "TRADING_REVIEW_IMPORT_PIN_DIRECTORY"

type importMainFixture struct {
	files    importing.PinInstallationOptions
	settings map[string]any
	values   map[string]string
	client   *http.Client
}

func newImportMainFixture(t *testing.T, h *harness, identity *importHTTPIdentity) importMainFixture {
	t.Helper()
	files := localInstallation(t)
	key := identity.options.Keys[0]
	public, err := x509.MarshalPKIXPublicKey(key.Public)
	if err != nil {
		t.Fatal(err)
	}
	certificate := identity.tlsCertificate
	encodedKey, err := x509.MarshalPKCS8PrivateKey(certificate.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Certificate[0]}))
	settings := map[string]any{
		"tlsCertificate": certPEM,
		"tlsPrivateKey":  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encodedKey})),
		"keys": []any{map[string]any{"issuer": key.Issuer, "kid": key.KID,
			"publicKey": string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: public}))}},
		"callers": []any{map[string]any{"id": "core-api", "credentials": []string{strings.Repeat("A", 43)},
			"readAllowed": false, "createImportAllowed": true}},
		"authorityEndpoint": identity.options.AuthorityEndpoint, "authorityRootCAs": certPEM,
		"authorityCredential": strings.Repeat("B", 43), "requestTimeout": "6s", "authorityTimeout": "4s",
		"maxInFlight": 1, "authorityConnections": 2, "maxConnections": 8,
		"metadataEnabled": false, "importCreateEnabled": true, "snowflakeNode": 37, "snowflakeTimeout": "1s",
		"importCreateSettings": map[string]any{
			"producerArtifactSha256": files.ActualBuilds.ProducerSHA256,
			"readerArtifactSha256":   files.ActualBuilds.ReaderSHA256,
			"computeArtifactSha256":  files.ActualBuilds.ComputeSHA256,
			"replayProbeTimeout":     "1s",
		},
	}

	db := h.pool.Config()
	dsn, err := url.Parse(db.ConnString())
	if err != nil {
		t.Fatal("fixture DB URL unavailable")
	}
	query := dsn.Query()
	query.Set("search_path", db.ConnConfig.RuntimeParams["search_path"])
	dsn.RawQuery = query.Encode()
	values := map[string]string{
		"TRADING_REVIEW_API_ADDR": "127.0.0.1:0", "TRADING_REVIEW_API_MODE": config.OwnerQuery,
		"TRADING_REVIEW_DATABASE_URL": dsn.String(), "TRADING_REVIEW_STARTUP_TIMEOUT": "8s",
		"TRADING_REVIEW_IMPORT_PIN_PREPARE_TIMEOUT": "3s", importPinDirectory: files.ArtifactDirectory,
		"TRADING_REVIEW_IMPORT_PIN_APPROVAL_FILE":           files.ApprovalFile,
		"TRADING_REVIEW_IMPORT_PIN_EXPECTED_RELEASE_SHA256": files.ReleaseSHA256,
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: identity.options.AuthorityRootCAs, MinVersion: tls.VersionTLS12}}
	t.Cleanup(transport.CloseIdleConnections)
	return importMainFixture{files: files, settings: settings, values: values, client: &http.Client{Transport: transport, Timeout: 8 * time.Second}}
}

func (f importMainFixture) lookup(t *testing.T) func(string) (string, bool) {
	t.Helper()
	raw, err := json.Marshal(f.settings)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "owner.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	f.values["TRADING_REVIEW_OWNER_QUERY_FILE"] = path
	return func(name string) (string, bool) { value, ok := f.values[name]; return value, ok }
}

type importMainLog struct {
	listening chan string
	draining  chan struct{}
}

func (l importMainLog) Write(p []byte) (int, error) {
	var event struct{ Msg, Address string }
	if json.Unmarshal(p, &event) == nil {
		switch event.Msg {
		case "listening":
			l.listening <- event.Address
		case "draining":
			close(l.draining)
		}
	}
	return len(p), nil
}

func startImportMain(t *testing.T, lookup func(string) (string, bool)) (string, context.CancelFunc, <-chan int, <-chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	log := importMainLog{listening: make(chan string, 1), draining: make(chan struct{})}
	done := make(chan int, 1)
	go func() {
		defer close(done)
		done <- bootstrap.Main(ctx, config.API, lookup, log)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case code := <-done:
			if code != 0 {
				t.Error("Go Main returned nonzero during cleanup", code)
			}
		case <-time.After(10 * time.Second):
			t.Error("Go Main did not exit during cleanup")
		}
	})

	select {
	case address := <-log.listening:
		return "https://" + address, cancel, done, log.draining
	case code := <-done:
		t.Fatal("Go Main exited before listening", code)
	case <-time.After(10 * time.Second):
		t.Fatal("Go Main did not listen")
	}
	return "", cancel, done, log.draining
}

func TestImportCreateMainSelectionAndPreparation(t *testing.T) {
	h := admissionSetup(t)
	identity := newImportHTTPIdentityAt(t, time.Now, nil)
	token := identity.sign(importAudience, importScope)
	for _, scenario := range []string{"disabled", "default-caller-denial", "missing-pin-setting", "missing-approval", "build-mismatch", "grant-without-selection", "wrong-caller"} {
		t.Run(scenario, func(t *testing.T) {
			f := newImportMainFixture(t, h, identity)
			caller := f.settings["callers"].([]any)[0].(map[string]any)
			switch scenario {
			case "disabled", "grant-without-selection":
				for _, name := range []string{"metadataEnabled", "importCreateEnabled", "importCreateSettings", "snowflakeNode", "snowflakeTimeout"} {
					delete(f.settings, name)
				}
				delete(f.values, importPinDirectory)
				if scenario == "disabled" {
					delete(caller, "createImportAllowed")
					caller["readAllowed"] = true
					base, _, _, _ := startImportMain(t, f.lookup(t))
					postImportAt(t, f.client, base, token, "disabled", importBody, 404, "RESOURCE_NOT_FOUND")
					return
				}
			case "default-caller-denial":
				delete(caller, "createImportAllowed")
				base, _, _, _ := startImportMain(t, f.lookup(t))
				postImportAt(t, f.client, base, token, "denied", importBody, 403, "CALLER_NOT_ALLOWED")
				return
			case "missing-pin-setting":
				delete(f.values, importPinDirectory)
			case "missing-approval":
				f.values["TRADING_REVIEW_IMPORT_PIN_APPROVAL_FILE"] += ".absent"
			case "build-mismatch":
				f.settings["importCreateSettings"].(map[string]any)["computeArtifactSha256"] = strings.Repeat("f", 64)
			case "wrong-caller":
				caller["id"] = "gateway"
			}

			log := importMainLog{listening: make(chan string, 1), draining: make(chan struct{})}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			if code := bootstrap.Main(ctx, config.API, f.lookup(t), log); code != 1 || len(log.listening) != 0 {
				t.Fatal("invalid Import setup reached the listener")
			}
		})
	}
	if identity.calls.Load() != 0 || count(t, h, "trading_import_sessions") != 0 {
		t.Fatal("startup or denied request performed business activity")
	}
}

func TestImportCreateMainPersistsAndDrains(t *testing.T) {
	h := admissionSetup(t)
	postgres.InstallMigration(t, h.ctx, h.pool, "platform/0001_snowflake_nodes.sql")
	_, err := h.pool.Exec(h.ctx, `INSERT INTO trading_review_snowflake_nodes VALUES (37,-1,0)`)
	if err != nil {
		t.Fatal("Snowflake fixture setup failed", err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	identity := newImportHTTPIdentityAt(t, time.Now, func(ctx context.Context, call int32) {
		if call == 3 {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
	})
	f := newImportMainFixture(t, h, identity)
	f.settings["metadataEnabled"] = true
	f.settings["callers"].([]any)[0].(map[string]any)["readAllowed"] = true
	base, cancel, done, draining := startImportMain(t, f.lookup(t))
	ready, err := f.client.Get(base + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	ready.Body.Close()
	if ready.StatusCode != http.StatusOK || identity.calls.Load() != 0 {
		t.Fatal("startup/readiness consulted request authority")
	}
	for _, path := range []string{f.files.ApprovalFile, f.files.ArtifactDirectory} {
		if err := os.Rename(path, path+".moved"); err != nil {
			t.Fatal("startup did not release pin files", err)
		}
	}

	token := identity.sign(importAudience, importScope)
	created := postImportAt(t, f.client, base, token, "main-original", importBody, 201, "")
	id, err := strconv.ParseInt(created["id"].(string), 10, 64)
	if err != nil || (id>>12)&1023 != 37 || created["status"] != "RECEIVED" {
		t.Fatal("invalid Import admission or Snowflake identity", created)
	}
	if _, err := h.pool.Exec(h.ctx, `UPDATE trading_import_sessions SET status='VALIDATING',validation_started_at=created_at WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	replay := postImportAt(t, f.client, base, token, "main-original", importBody, 201, "")
	if replay["id"] != created["id"] || replay["status"] != "VALIDATING" {
		t.Fatal("Main did not return the current original Session", replay)
	}

	pending := newImportRequest(t, base, token, "main-drain", importBody)
	status := make(chan int, 1)
	go func() {
		response, err := f.client.Do(pending)
		if err != nil {
			status <- 0
			return
		}
		defer response.Body.Close()
		_, _ = io.Copy(io.Discard, response.Body)
		status <- response.StatusCode
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("Import request did not reach authority before shutdown")
	}
	metadata := newImportRequest(t, base, identity.sign("refinvest:trading-review:owner-query:v1", "trading-review:owner:read"), "unused", "")
	metadata.Method = http.MethodGet
	metadata.URL.Path = "/internal/trading-review/v1/books/" + request().BookID
	busy, err := f.client.Do(metadata)
	if err != nil {
		t.Fatal(err)
	}
	busy.Body.Close()
	if busy.StatusCode != http.StatusServiceUnavailable || identity.calls.Load() != 3 {
		t.Fatal("metadata bypassed Import's shared authority slot")
	}
	cancel()
	select {
	case <-draining:
	case <-time.After(3 * time.Second):
		t.Fatal("Go Main did not enter drain")
	}
	select {
	case <-done:
		t.Fatal("Go Main stopped while Import was in flight")
	default:
	}
	close(release)
	if got := <-status; got != 201 {
		t.Fatal("admitted Import did not finish with 201 during drain", got)
	}
	if code := <-done; code != 0 {
		t.Fatal("Go Main failed to join", code)
	}
	if count(t, h, "trading_idempotency") != 2 || count(t, h, "trading_import_sessions") != 2 {
		t.Fatal("Go Main replay or drain persisted an incorrect number of rows")
	}
}
