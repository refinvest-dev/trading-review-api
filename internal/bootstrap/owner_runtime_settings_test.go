package bootstrap

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
)

// ownerSettings is one valid trust file. A case changes it in one place.
type ownerSettings struct {
	file, caller, key map[string]any
}

// ownerSettingsJSON is made once, because its RSA keys are slow to generate.
var (
	ownerSettingsOnce sync.Once
	ownerSettingsJSON []byte
)

func newOwnerSettings(t *testing.T) ownerSettings {
	t.Helper()
	ownerSettingsOnce.Do(func() {
		raw, err := json.Marshal(ownerMaterial(t))
		if err != nil {
			t.Fatal(err)
		}
		ownerSettingsJSON = raw
	})
	var file map[string]any
	if err := json.Unmarshal(ownerSettingsJSON, &file); err != nil {
		t.Fatal(err)
	}

	return ownerSettings{
		file:   file,
		caller: file["callers"].([]any)[0].(map[string]any),
		key:    file["keys"].([]any)[0].(map[string]any),
	}
}

func (s ownerSettings) json(t *testing.T) []byte {
	t.Helper()
	raw, err := json.Marshal(s.file)
	if err != nil {
		t.Fatal(err)
	}

	return raw
}

func (s ownerSettings) decode(t *testing.T) (ownerRuntime, error) {
	t.Helper()

	return decodeOwnerRuntime(s.json(t), 10*time.Second)
}

func (s ownerSettings) mustAccept(t *testing.T) ownerRuntime {
	t.Helper()
	result, err := s.decode(t)
	if err != nil {
		t.Fatal("valid settings refused")
	}

	return result
}

func (s ownerSettings) mustRefuse(t *testing.T) {
	t.Helper()
	if _, err := s.decode(t); err != errOwnerRuntime {
		t.Fatalf("error = %v", err)
	}
}

// allocateID adds what an operation that creates an ID needs.
func (s ownerSettings) allocateID(node any, timeout string) {
	s.file["snowflakeNode"], s.file["snowflakeTimeout"] = node, timeout
}

func pemText(kind string, headers map[string]string, content []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: kind, Headers: headers, Bytes: content}))
}

func pemContent(t *testing.T, text any) []byte {
	t.Helper()
	block, _ := pem.Decode([]byte(text.(string)))
	if block == nil {
		t.Fatal("fixture is not PEM")
	}

	return block.Bytes
}

// ownerCertificate is a self-signed certificate that is valid between the two offsets from now.
func ownerCertificate(t *testing.T, isCA bool, from, to time.Duration) (certificate, key string) {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(from), NotAfter: time.Now().Add(to),
		IsCA: isCA, BasicConstraintsValid: true,
	}
	signed, err := x509.CreateCertificate(rand.Reader, template, template, &private.PublicKey, private)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := x509.MarshalECPrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}

	return pemText("CERTIFICATE", nil, signed), pemText("EC PRIVATE KEY", nil, encoded)
}

func TestOwnerRuntimeServesOnlyCurrentTLSWithItsCertificate(t *testing.T) {
	s := newOwnerSettings(t)
	served := s.mustAccept(t).tls

	if served.MinVersion != tls.VersionTLS12 || !slices.Equal(served.NextProtos, []string{"http/1.1"}) {
		t.Fatalf("TLS from %x with %q", served.MinVersion, served.NextProtos)
	}
	want := pemContent(t, s.file["tlsCertificate"])
	if len(served.Certificates) != 1 || !bytes.Equal(served.Certificates[0].Certificate[0], want) {
		t.Fatal("another certificate is served")
	}
}

func TestOwnerRuntimeKeepsItsLimits(t *testing.T) {
	s := newOwnerSettings(t)
	s.file["maxInFlight"], s.file["authorityConnections"], s.file["maxConnections"] = 5, 6, 7
	s.file["accountCreateEnabled"] = true
	s.allocateID(25, "500ms")
	result := s.mustAccept(t)

	if result.admission.MaxInFlight != 5 || result.admission.AuthorityConnections != 6 || result.maxConnections != 7 {
		t.Fatalf("limits = %d, %d, %d", result.admission.MaxInFlight, result.admission.AuthorityConnections, result.maxConnections)
	}
	if result.admission.RequestTimeout != 2*time.Second || result.admission.AuthorityTimeout != time.Second {
		t.Fatalf("timeouts = %v, %v", result.admission.RequestTimeout, result.admission.AuthorityTimeout)
	}
	if result.snowflakeNode != 25 || result.snowflakeTimeout != 500*time.Millisecond {
		t.Fatalf("node %d within %v", result.snowflakeNode, result.snowflakeTimeout)
	}
}

func TestOwnerRuntimeKeepsWhomItTrusts(t *testing.T) {
	s := newOwnerSettings(t)
	admission := s.mustAccept(t).admission

	public, err := x509.ParsePKIXPublicKey(pemContent(t, s.key["publicKey"]))
	if err != nil {
		t.Fatal(err)
	}
	if len(admission.Keys) != 1 || admission.Keys[0].Issuer != s.key["issuer"] || admission.Keys[0].KID != s.key["kid"] ||
		!admission.Keys[0].Public.Equal(public) {
		t.Fatal("another verification key")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(s.file["authorityRootCAs"].(string))) || !roots.Equal(admission.AuthorityRootCAs) {
		t.Fatal("other root CAs")
	}
	if admission.AuthorityEndpoint != s.file["authorityEndpoint"] || admission.Now == nil {
		t.Fatalf("endpoint = %q", admission.AuthorityEndpoint)
	}
}

func TestOwnerRuntimeKeepsEachPermissionOfACaller(t *testing.T) {
	for name, allowed := range map[string]func(tradingrecord.OwnerQueryCaller) bool{
		"readAllowed":          func(c tradingrecord.OwnerQueryCaller) bool { return c.ReadAllowed },
		"listAccountsAllowed":  func(c tradingrecord.OwnerQueryCaller) bool { return c.ListAccountsAllowed },
		"listBooksAllowed":     func(c tradingrecord.OwnerQueryCaller) bool { return c.ListBooksAllowed },
		"createAccountAllowed": func(c tradingrecord.OwnerQueryCaller) bool { return c.CreateAccountAllowed },
		"createBookAllowed":    func(c tradingrecord.OwnerQueryCaller) bool { return c.CreateBookAllowed },
	} {
		t.Run(name, func(t *testing.T) {
			for _, want := range []bool{true, false} {
				s := newOwnerSettings(t)
				s.caller["readAllowed"] = false
				s.caller[name] = want
				if got := allowed(s.mustAccept(t).admission.Callers[0]); got != want {
					t.Fatalf("permission = %v, want %v", got, want)
				}
			}
		})
	}
}

func TestOwnerRuntimeGivesNoCredentialToAnEndedRequest(t *testing.T) {
	result := newOwnerSettings(t).mustAccept(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if credential, err := result.admission.AuthorityCredential(ctx); credential != "" || err != context.Canceled {
		t.Fatalf("error = %v", err)
	}
}

func TestOwnerRuntimeAcceptsEachLimit(t *testing.T) {
	for name, change := range map[string]func(ownerSettings){
		"most requests in flight":    func(s ownerSettings) { s.file["maxInFlight"] = 1024 },
		"most authority connections": func(s ownerSettings) { s.file["authorityConnections"] = 1024 },
		"most connections":           func(s ownerSettings) { s.file["maxConnections"] = 1024 },
		"one connection":             func(s ownerSettings) { s.file["maxConnections"] = 1 },
		"authority uses the request": func(s ownerSettings) { s.file["authorityTimeout"] = s.file["requestTimeout"] },
		"most keys":                  func(s ownerSettings) { s.file["keys"] = slices.Repeat([]any{s.key}, 32) },
		"most callers":               func(s ownerSettings) { s.file["callers"] = slices.Repeat([]any{s.caller}, 64) },
		"most root CAs": func(s ownerSettings) {
			s.file["authorityRootCAs"] = strings.Repeat(s.file["authorityRootCAs"].(string), 32)
		},
		"shortest credential": func(s ownerSettings) { s.file["authorityCredential"] = strings.Repeat("x", 43) },
		"longest credential":  func(s ownerSettings) { s.file["authorityCredential"] = strings.Repeat("x", 128) },
		"every credential character": func(s ownerSettings) {
			s.file["authorityCredential"] = strings.Repeat("AMZamz059_-", 4)
		},
		"smallest list response": func(s ownerSettings) {
			s.file["importSessionListEnabled"], s.file["importSessionListResponseBytes"] = true, 1
		},
		"last node, ID uses the request": func(s ownerSettings) {
			s.file["accountCreateEnabled"] = true
			s.allocateID(1023, s.file["requestTimeout"].(string))
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newOwnerSettings(t)
			change(s)
			s.mustAccept(t)
		})
	}
}

func TestOwnerRuntimeRefusesAnInvalidValue(t *testing.T) {
	for name, change := range map[string]func(ownerSettings){
		"requests in flight":         func(s ownerSettings) { s.file["maxInFlight"] = 1025 },
		"authority connections":      func(s ownerSettings) { s.file["authorityConnections"] = 1025 },
		"connections":                func(s ownerSettings) { s.file["maxConnections"] = 1025 },
		"no authority timeout":       func(s ownerSettings) { s.file["authorityTimeout"] = "0s" },
		"negative authority timeout": func(s ownerSettings) { s.file["authorityTimeout"] = "-1s" },
		"empty authority endpoint":   func(s ownerSettings) { s.file["authorityEndpoint"] = "" },
		"no keys":                    func(s ownerSettings) { s.file["keys"] = []any{} },
		"too many keys":              func(s ownerSettings) { s.file["keys"] = slices.Repeat([]any{s.key}, 33) },
		"no callers":                 func(s ownerSettings) { s.file["callers"] = []any{} },
		"too many callers":           func(s ownerSettings) { s.file["callers"] = slices.Repeat([]any{s.caller}, 65) },
		"caller ID type":             func(s ownerSettings) { s.caller["id"] = 1 },
		"caller credentials type":    func(s ownerSettings) { s.caller["credentials"] = 1 },
		"caller permission type":     func(s ownerSettings) { s.caller["readAllowed"] = "true" },
		"negative node": func(s ownerSettings) {
			s.file["accountCreateEnabled"] = true
			s.allocateID(-1, "1s")
		},
		"node without an ID to create":    func(s ownerSettings) { s.file["snowflakeNode"] = 1 },
		"timeout without an ID to create": func(s ownerSettings) { s.file["snowflakeTimeout"] = "1s" },
	} {
		t.Run(name, func(t *testing.T) {
			s := newOwnerSettings(t)
			change(s)
			s.mustRefuse(t)
		})
	}
}

func TestOwnerRuntimeRefusesAMalformedAuthorityCredential(t *testing.T) {
	refused := []string{strings.Repeat("x", 42), strings.Repeat("x", 129)}
	// These are next to the allowed ranges of characters.
	for _, c := range "/:@[`{" {
		refused = append(refused, strings.Repeat("x", 43)+string(c))
	}

	for _, credential := range refused {
		s := newOwnerSettings(t)
		s.file["authorityCredential"] = credential
		if _, err := s.decode(t); err != errOwnerRuntime {
			t.Errorf("%q: error = %v", credential, err)
		}
	}
}

func TestOwnerRuntimeRefusesACertificateItCannotServe(t *testing.T) {
	for name, valid := range map[string]struct{ from, to time.Duration }{
		"expired":       {-2 * time.Hour, -time.Hour},
		"not yet valid": {time.Hour, 2 * time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			s := newOwnerSettings(t)
			s.file["tlsCertificate"], s.file["tlsPrivateKey"] = ownerCertificate(t, false, valid.from, valid.to)
			s.mustRefuse(t)
		})
	}
}

func TestOwnerRuntimeRefusesUnusableRootCAs(t *testing.T) {
	root := newOwnerSettings(t).file["authorityRootCAs"].(string)
	content := pemContent(t, root)
	server, _ := ownerCertificate(t, false, -time.Hour, time.Hour)
	for name, text := range map[string]string{
		"blank":             " \n",
		"not a CA":          server,
		"another PEM type":  pemText("TRUSTED CERTIFICATE", nil, content),
		"PEM headers":       pemText("CERTIFICATE", map[string]string{"note": "x"}, content),
		"not a certificate": pemText("CERTIFICATE", nil, []byte("x")),
		"too many":          strings.Repeat(root, 33),
	} {
		t.Run(name, func(t *testing.T) {
			s := newOwnerSettings(t)
			s.file["authorityRootCAs"] = text
			s.mustRefuse(t)
		})
	}
}

func TestOwnerRuntimeRefusesAnUnusableVerificationKey(t *testing.T) {
	public := newOwnerSettings(t).key["publicKey"].(string)
	content := pemContent(t, public)
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	notRSA, err := x509.MarshalPKIXPublicKey(&private.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]struct {
		field string
		value any
	}{
		"issuer type":      {"issuer", 1},
		"key ID type":      {"kid", 1},
		"not PEM":          {"publicKey", "x"},
		"another PEM type": {"publicKey", pemText("RSA PUBLIC KEY", nil, content)},
		"PEM headers":      {"publicKey", pemText("PUBLIC KEY", map[string]string{"note": "x"}, content)},
		"two keys":         {"publicKey", public + public},
		"not RSA":          {"publicKey", pemText("PUBLIC KEY", nil, notRSA)},
	} {
		t.Run(name, func(t *testing.T) {
			s := newOwnerSettings(t)
			s.key[change.field] = change.value
			s.mustRefuse(t)
		})
	}
}

// A permission needs its own operation to be on, and only core-api may hold one of these.
func TestOwnerRuntimeGrantsAnOperationOnlyToCoreWhileItIsOn(t *testing.T) {
	features := ownerFeatureSettings(t)
	for _, operation := range []struct {
		enabled, permission string
		extra               map[string]any
		allocatesID         bool
	}{
		{"accountDeleteEnabled", "deleteAccountAllowed", nil, true},
		{"bookDeleteEnabled", "deleteBookAllowed", nil, true},
		{"importArtifactDeleteEnabled", "deleteArtifactAllowed", nil, true},
		{"importSessionDeleteEnabled", "deleteImportSessionAllowed", nil, true},
		{"importArtifactUploadEnabled", "uploadArtifactAllowed", features["importArtifactUpload"], true},
		{"importCreateEnabled", "createImportAllowed", features["importCreate"], true},
		{"importValidateEnabled", "validateImportAllowed", features["importValidate"], false},
		{"importSessionGetEnabled", "getImportSessionAllowed", nil, false},
		{"importSessionListEnabled", "listImportSessionsAllowed", map[string]any{"importSessionListResponseBytes": 1024}, false},
		{"ledgerRevisionGetEnabled", "getLedgerRevisionAllowed", nil, false},
		{"ledgerRevisionListEnabled", "listLedgerRevisionsAllowed", map[string]any{"ledgerRevisionListResponseBytes": 1024}, false},
	} {
		t.Run(operation.permission, func(t *testing.T) {
			on := func() ownerSettings {
				s := newOwnerSettings(t)
				s.file["metadataEnabled"], s.file[operation.enabled] = false, true
				s.caller[operation.permission] = true
				for name, value := range operation.extra {
					s.file[name] = value
				}
				if operation.allocatesID {
					s.allocateID(25, "1s")
				}
				return s
			}
			on().mustAccept(t)

			other := on()
			other.caller["id"] = "gateway"
			other.mustRefuse(t)

			off := newOwnerSettings(t)
			off.caller[operation.permission] = true
			off.mustRefuse(t)
		})
	}
}

// ownerFeatureSettings are the valid settings of each feature that has its own, by the prefix of its names.
func ownerFeatureSettings(t *testing.T) map[string]map[string]any {
	t.Helper()
	root, digest := t.TempDir(), strings.Repeat("ab", 32)

	return map[string]map[string]any{
		"importCreate": {"importCreateSettings": map[string]any{
			"producerArtifactSha256": digest, "readerArtifactSha256": digest, "computeArtifactSha256": digest,
			"replayProbeTimeout": "500ms",
		}},
		"importValidate": {"importValidateSettings": validateSettings()},
		"importArtifactUpload": {"importArtifactUploadSettings": map[string]any{
			"root": root, "storageId": "store-1", "keyFile": filepath.Join(root, "key"), "keyVersion": "k1",
			"candidateTTL": "10m",
		}},
		"normalizationArtifactGrant": {"normalizationArtifactGrantSettings": map[string]any{
			"root": root, "storageId": "store-1", "keyFile": filepath.Join(root, "key"), "keyVersion": "k1",
			"secretFile": filepath.Join(root, "secret"), "baseURL": "https://trading-review.test",
			"maxConcurrent": 2, "downloadTimeout": "1m",
		}},
		"analysisInputGrant": {"analysisInputGrantSettings": analysisGrantSettingsValues(t)},
	}
}

func TestOwnerRuntimeReadsAFeatureOnlyWithItsOwnSettings(t *testing.T) {
	features := ownerFeatureSettings(t)
	for _, feature := range []struct {
		name, enabled string
		allocatesID   bool
		kept          func(ownerRuntime) bool
	}{
		{"importCreate", "importCreateEnabled", true,
			func(r ownerRuntime) bool { return r.importCreate.replayProbeTimeout == 500*time.Millisecond }},
		{"importValidate", "importValidateEnabled", false,
			func(r ownerRuntime) bool { return r.importValidate.maxAttempts == 5 }},
		{"importArtifactUpload", "importArtifactUploadEnabled", true,
			func(r ownerRuntime) bool { return r.importUpload.candidateTTL == 10*time.Minute }},
		{"normalizationArtifactGrant", "normalizationArtifactGrantsEnabled", false,
			func(r ownerRuntime) bool { return r.artifactGrants.downloadTimeout == time.Minute }},
		{"analysisInputGrant", "analysisInputGrantsEnabled", false,
			func(r ownerRuntime) bool { return r.analysisGrants.DownloadTimeout == time.Minute }},
	} {
		t.Run(feature.name, func(t *testing.T) {
			field := feature.name + "Settings"
			on := func(value any) ownerSettings {
				s := newOwnerSettings(t)
				s.file[feature.enabled], s.file[field] = true, value
				if feature.allocatesID {
					s.allocateID(25, "1s")
				}
				return s
			}
			if !feature.kept(on(features[feature.name][field]).mustAccept(t)) {
				t.Fatal("settings lost")
			}
			on(map[string]any{}).mustRefuse(t)

			missing := on(nil)
			delete(missing.file, field)
			missing.mustRefuse(t)

			off := newOwnerSettings(t)
			off.file[field] = features[feature.name][field]
			off.mustRefuse(t)
		})
	}
}

func TestReadOwnerRuntimeReadsOnlyABoundedRegularFile(t *testing.T) {
	s := newOwnerSettings(t)
	raw := s.json(t)
	s.file["maxConnections"] = 0
	invalid := s.json(t)
	root := t.TempDir()
	write := func(name string, content []byte) string {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	// Spaces after the object keep it valid, so only the size can refuse it.
	padded := func(size int) []byte { return append(bytes.Clone(raw), bytes.Repeat([]byte(" "), size-len(raw))...) }

	if _, err := readOwnerRuntime(t.Context(), write("largest", padded(64<<10)), 10*time.Second); err != nil {
		t.Fatal("largest file refused")
	}
	for name, path := range map[string]string{
		"too large":     write("too-large", padded(64<<10+1)),
		"invalid value": write("invalid", invalid),
		"no file":       filepath.Join(root, "absent"),
		"no directory":  filepath.Join(root, "absent", "file"),
		"a directory":   root,
	} {
		t.Run(name, func(t *testing.T) {
			result, err := readOwnerRuntime(t.Context(), path, 10*time.Second)
			if err != errOwnerRuntime || !reflect.DeepEqual(result, ownerRuntime{}) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestReadOwnerRuntimeReportsTheEndOfStartup(t *testing.T) {
	path := ownerFile(t, newOwnerSettings(t).file)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := readOwnerRuntime(ctx, path, 10*time.Second); err != context.Canceled {
		t.Fatalf("error = %v", err)
	}
}
