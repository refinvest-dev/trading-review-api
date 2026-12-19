package bootstrap

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/logging"
)

func ownerMaterial(t *testing.T) map[string]any {
	t.Helper()
	serverKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signingKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "owner runtime fixture"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &serverKey.PublicKey, serverKey)
	if err != nil {
		t.Fatal(err)
	}
	public, err := x509.MarshalPKIXPublicKey(&signingKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	certificate := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	return map[string]any{
		"tlsCertificate": certificate,
		"tlsPrivateKey":  string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(serverKey)})),
		"keys": []any{map[string]any{"issuer": "https://fixture.invalid/delegation", "kid": "fixture-key",
			"publicKey": string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: public}))}},
		"callers":           []any{map[string]any{"id": "core-api", "credentials": []string{strings.Repeat("A", 43)}, "readAllowed": true}},
		"authorityEndpoint": "https://127.0.0.1:9443/internal/trading-review/v1/delegations/check",
		"authorityRootCAs":  certificate, "authorityCredential": strings.Repeat("B", 43),
		"requestTimeout": "2s", "authorityTimeout": "1s", "maxInFlight": 2, "authorityConnections": 2, "maxConnections": 4,
	}
}

func ownerFile(t *testing.T, values map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "private.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOwnerRuntimeRejectsAmbiguousOrIncompleteTrustFiles(t *testing.T) {
	material := ownerMaterial(t)
	raw, _ := json.Marshal(material)
	if _, err := decodeOwnerRuntime(raw, 10*time.Second); err != nil {
		t.Fatal("valid trust snapshot rejected")
	}
	for _, change := range []func(map[string]any){
		func(v map[string]any) { delete(v, "tlsPrivateKey") },
		func(v map[string]any) { v["tlsPrivateKey"] = nil },
		func(v map[string]any) { v["extra"] = true },
		func(v map[string]any) { v["requestTimeout"] = "10s" },
		func(v map[string]any) { v["authorityTimeout"] = "3s" },
		func(v map[string]any) { v["maxInFlight"] = 1.5 },
		func(v map[string]any) { v["maxConnections"] = 0 },
		func(v map[string]any) { v["authorityCredential"] = strings.Repeat("A", 43) },
		func(v map[string]any) { v["authorityRootCAs"] = "not a certificate" },
		func(v map[string]any) {
			v["keys"] = []any{map[string]any{"issuer": "issuer", "kid": "key", "publicKey": v["tlsPrivateKey"]}}
		},
	} {
		copy := make(map[string]any)
		for key, value := range material {
			copy[key] = value
		}
		change(copy)
		invalid, _ := json.Marshal(copy)
		if _, err := decodeOwnerRuntime(invalid, 10*time.Second); err == nil {
			t.Fatal("invalid trust snapshot accepted")
		}
	}
	for _, invalid := range [][]byte{append(bytes.Clone(raw), []byte("{}")...),
		append(bytes.Clone(raw[:len(raw)-1]), []byte(`,"maxConnections":4}`)...),
		bytes.Replace(raw, []byte(`"core-api"`), []byte(`"\uD800"`), 1)} {
		if _, err := decodeOwnerRuntime(invalid, 10*time.Second); err == nil {
			t.Fatal("ambiguous JSON accepted")
		}
	}
}

func TestOwnerRuntimeFileSnapshotAndFailureRedaction(t *testing.T) {
	path := ownerFile(t, ownerMaterial(t))
	prepared, err := readOwnerRuntime(testStartup(t), path, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("private-invalid-replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if credential, err := prepared.admission.AuthorityCredential(context.Background()); err != nil || credential != strings.Repeat("B", 43) {
		t.Fatal("prepared credential reread mutable file")
	}
	if _, err := readOwnerRuntime(testStartup(t), path, 10*time.Second); err != errOwnerRuntime || strings.Contains(err.Error(), path) {
		t.Fatal("invalid file leaked details or reused an old snapshot")
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), (64<<10)+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readOwnerRuntime(testStartup(t), path, 10*time.Second); err != errOwnerRuntime {
		t.Fatal("oversized trust file accepted")
	}
}

func TestOwnerRuntimeSelectsDeletionWithItsOwnCallerPermission(t *testing.T) {
	for _, operation := range []struct {
		name, selector, permission string
	}{
		{"Book", "bookDeleteEnabled", "deleteBookAllowed"},
		{"Account", "accountDeleteEnabled", "deleteAccountAllowed"},
	} {
		t.Run(operation.name, func(t *testing.T) {
			material := ownerMaterial(t)
			material["metadataEnabled"], material[operation.selector] = false, true
			material["snowflakeNode"], material["snowflakeTimeout"] = 25, "1s"
			caller := material["callers"].([]any)[0].(map[string]any)
			caller["readAllowed"], caller[operation.permission] = false, true

			decode := func() (ownerRuntime, error) {
				raw, err := json.Marshal(material)
				if err != nil {
					t.Fatal(err)
				}
				return decodeOwnerRuntime(raw, 10*time.Second)
			}
			selected, err := decode()
			if err != nil || selected.metadataEnabled || !selected.allocatesID() {
				t.Fatalf("standalone deletion selector: %v", err)
			}
			account := operation.name == "Account"
			if selected.accountDeleteEnabled != account || selected.bookDeleteEnabled == account ||
				selected.admission.Callers[0].DeleteAccountAllowed != account || selected.admission.Callers[0].DeleteBookAllowed == account {
				t.Fatal("deletion selector and permission must affect the same operation")
			}

			caller["id"] = "gateway"
			if _, err := decode(); err == nil {
				t.Fatal("deletion permission accepted an unsupported caller")
			}
			caller["id"] = "core-api"
			material["metadataEnabled"], material[operation.selector] = true, false
			delete(material, "snowflakeNode")
			delete(material, "snowflakeTimeout")
			if _, err := decode(); err == nil {
				t.Fatal("deletion caller permission bypassed the selector")
			}
		})
	}
}

func TestOwnerRuntimeSelectsRawArtifactDeletionWithItsOwnCallerPermission(t *testing.T) {
	material := ownerMaterial(t)
	material["metadataEnabled"], material["importArtifactDeleteEnabled"] = false, true
	material["snowflakeNode"], material["snowflakeTimeout"] = 25, "1s"
	caller := material["callers"].([]any)[0].(map[string]any)
	caller["readAllowed"], caller["deleteArtifactAllowed"] = false, true

	decode := func() (ownerRuntime, error) {
		raw, err := json.Marshal(material)
		if err != nil {
			t.Fatal(err)
		}
		return decodeOwnerRuntime(raw, 10*time.Second)
	}
	selected, err := decode()
	if err != nil || selected.metadataEnabled || !selected.allocatesID() || !selected.artifactDeleteEnabled ||
		selected.accountDeleteEnabled || selected.bookDeleteEnabled || selected.importUploadEnabled {
		t.Fatalf("standalone Raw-only deletion selector: %v", err)
	}
	permission := selected.admission.Callers[0]
	if !permission.DeleteArtifactAllowed || permission.UploadArtifactAllowed || permission.DeleteAccountAllowed || permission.DeleteBookAllowed {
		t.Fatal("Raw-only deletion permission must not widen another operation")
	}

	caller["id"] = "gateway"
	if _, err := decode(); err == nil {
		t.Fatal("Raw-only deletion permission accepted an unsupported caller")
	}
	caller["id"] = "core-api"
	material["metadataEnabled"], material["importArtifactDeleteEnabled"] = true, false
	delete(material, "snowflakeNode")
	delete(material, "snowflakeTimeout")
	if _, err := decode(); err == nil {
		t.Fatal("Raw-only deletion caller permission bypassed the selector")
	}
}

func TestOwnerRuntimeSelectsImportSessionDeletionWithItsOwnCallerPermission(t *testing.T) {
	material := ownerMaterial(t)
	material["metadataEnabled"], material["importSessionDeleteEnabled"] = false, true
	material["snowflakeNode"], material["snowflakeTimeout"] = 25, "1s"
	caller := material["callers"].([]any)[0].(map[string]any)
	caller["readAllowed"], caller["deleteImportSessionAllowed"] = false, true

	decode := func() (ownerRuntime, error) {
		raw, err := json.Marshal(material)
		if err != nil {
			t.Fatal(err)
		}
		return decodeOwnerRuntime(raw, 10*time.Second)
	}
	selected, err := decode()
	if err != nil || selected.metadataEnabled || !selected.allocatesID() || !selected.sessionDeleteEnabled ||
		selected.artifactDeleteEnabled || selected.accountDeleteEnabled || selected.bookDeleteEnabled || selected.importUploadEnabled {
		t.Fatalf("standalone ImportSession deletion selector: %v", err)
	}
	permission := selected.admission.Callers[0]
	if !permission.DeleteImportSessionAllowed || permission.DeleteArtifactAllowed || permission.UploadArtifactAllowed || permission.DeleteAccountAllowed || permission.DeleteBookAllowed {
		t.Fatal("ImportSession deletion permission must not widen another operation")
	}

	caller["id"] = "gateway"
	if _, err := decode(); err == nil {
		t.Fatal("ImportSession deletion permission accepted an unsupported caller")
	}
	caller["id"] = "core-api"
	material["metadataEnabled"], material["importSessionDeleteEnabled"] = true, false
	delete(material, "snowflakeNode")
	delete(material, "snowflakeTimeout")
	if _, err := decode(); err == nil {
		t.Fatal("ImportSession deletion caller permission bypassed the selector")
	}
}

func TestOwnerRuntimeMountsTLSAndDrainsBeforeResourceClose(t *testing.T) {
	for _, selected := range []struct {
		name                     string
		account, rawDel, session bool
	}{
		{"account_delete_off", false, false, false},
		{"account_delete_on", true, false, false},
		{"raw_artifact_delete_on", false, true, false},
		{"import_session_delete_on", false, false, true},
	} {
		t.Run(selected.name, func(t *testing.T) {
			checkOwnerRuntimeTLS(t, selected.account, selected.rawDel, selected.session)
		})
	}
}

func checkOwnerRuntimeTLS(t *testing.T, accountDeleteEnabled, rawArtifactDeleteEnabled, sessionDeleteEnabled bool) {
	t.Helper()
	cfg := runtimeConfig(t, config.API)
	cfg.Address = "127.0.0.1:0"
	cfg.APIMode = config.OwnerQuery
	material := ownerMaterial(t)
	if accountDeleteEnabled {
		material["accountDeleteEnabled"] = true
		material["snowflakeNode"], material["snowflakeTimeout"] = 25, "1s"
		material["callers"].([]any)[0].(map[string]any)["deleteAccountAllowed"] = true
	}
	if rawArtifactDeleteEnabled {
		material["importArtifactDeleteEnabled"] = true
		material["snowflakeNode"], material["snowflakeTimeout"] = 25, "1s"
		material["callers"].([]any)[0].(map[string]any)["deleteArtifactAllowed"] = true
	}
	if sessionDeleteEnabled {
		material["importSessionDeleteEnabled"] = true
		material["snowflakeNode"], material["snowflakeTimeout"] = 25, "1s"
		material["callers"].([]any)[0].(map[string]any)["deleteImportSessionAllowed"] = true
	}
	cfg.OwnerQueryFile = ownerFile(t, material)
	logger := logging.New(io.Discard, slog.LevelInfo, cfg.Role)
	lc := net.ListenConfig{}
	r, listener, err := prepareRuntime(context.Background(), cfg, logger, open, lc.Listen)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		defer close(done)
		done <- r.serve(ctx, listener)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("owner runtime did not join")
		}
	})
	roots, _ := ownerRootCAs(material["tlsCertificate"].(string))
	transport := &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
	accountStatus := http.StatusNotFound
	if accountDeleteEnabled {
		accountStatus = http.StatusUnauthorized
	}
	artifactStatus := http.StatusNotFound
	if rawArtifactDeleteEnabled {
		artifactStatus = http.StatusUnauthorized
	}
	sessionStatus := http.StatusNotFound
	if sessionDeleteEnabled {
		sessionStatus = http.StatusUnauthorized
	}
	for _, tc := range []struct {
		method string
		path   string
		status int
	}{
		{http.MethodGet, "/livez", 200},
		{http.MethodGet, "/readyz", 200},
		{http.MethodGet, "/internal/trading-review/v1/accounts/1", 401},
		{http.MethodGet, "/internal/trading-review/v1/books/1", 401},
		{http.MethodGet, "/internal/trading-review/v1/accounts", 404},
		{http.MethodDelete, "/internal/trading-review/v1/accounts/1", accountStatus},
		{http.MethodDelete, "/internal/trading-review/v1/books/1", 404},
		{http.MethodDelete, "/internal/trading-review/v1/source-artifacts/1", artifactStatus},
		{http.MethodDelete, "/internal/trading-review/v1/import-sessions/1", sessionStatus},
	} {
		request, err := http.NewRequestWithContext(ctx, tc.method, "https://"+listener.Addr().String()+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := client.Do(request)
		if err != nil {
			t.Fatal("runtime TLS request failed", err)
		}
		_, _ = io.Copy(io.Discard, response.Body)
		response.Body.Close()
		if response.StatusCode != tc.status {
			t.Fatalf("unexpected runtime response: %s %d", tc.path, response.StatusCode)
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if r.ownerClose != nil || r.pool.Ping(context.Background()) == nil {
		t.Fatal("owned resources remained open after joined shutdown")
	}
}
