package bootstrap

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/strictjson"
)

var errOwnerRuntime = errors.New("owner query startup configuration invalid")

type ownerRuntime struct {
	metadataEnabled         bool
	accountListEnabled      bool
	bookListEnabled         bool
	accountCreateEnabled    bool
	bookCreateEnabled       bool
	bookDeleteEnabled       bool
	accountDeleteEnabled    bool
	importCreateEnabled     bool
	importValidateEnabled   bool
	importUploadEnabled     bool
	artifactDeleteEnabled   bool
	sessionDeleteEnabled    bool
	importSessionGetEnabled bool
	importSessionListBytes  int
	artifactGrantsEnabled   bool
	artifactGrants          artifactGrantRuntime
	analysisGrantsEnabled   bool
	analysisGrants          AnalysisInputGrantSettings
	importCreate            importCreateRuntime
	importValidate          importValidateRuntime
	importUpload            importUploadRuntime
	snowflakeNode           int64
	snowflakeTimeout        time.Duration
	tls                     *tls.Config
	admission               tradingrecord.OwnerQueryAdmissionOptions
	maxConnections          int
}

func (s ownerRuntime) hasRoute() bool {
	return s.metadataEnabled || s.accountListEnabled || s.bookListEnabled ||
		s.accountCreateEnabled || s.bookCreateEnabled || s.bookDeleteEnabled || s.accountDeleteEnabled || s.importCreateEnabled || s.importSessionGetEnabled ||
		s.importValidateEnabled || s.importUploadEnabled || s.artifactDeleteEnabled || s.sessionDeleteEnabled ||
		s.importSessionListBytes > 0
}

func (s ownerRuntime) allocatesID() bool {
	return s.accountCreateEnabled || s.bookCreateEnabled || s.bookDeleteEnabled || s.accountDeleteEnabled || s.importCreateEnabled || s.importUploadEnabled ||
		s.artifactDeleteEnabled || s.sessionDeleteEnabled
}

func readOwnerRuntime(ctx context.Context, path string, writeTimeout time.Duration) (ownerRuntime, error) {
	var result ownerRuntime
	if err := ctx.Err(); err != nil {
		return result, err
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return result, errOwnerRuntime
	}
	defer root.Close()
	info, err := root.Lstat(filepath.Base(path))
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<10 {
		return result, errOwnerRuntime
	}
	file, err := root.Open(filepath.Base(path))
	if err != nil {
		return result, errOwnerRuntime
	}
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<10 {
		_ = file.Close()
		return result, errOwnerRuntime
	}
	raw, readErr := io.ReadAll(io.LimitReader(file, (64<<10)+1))
	closeErr := file.Close()
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if readErr != nil || closeErr != nil || len(raw) > 64<<10 {
		return result, errOwnerRuntime
	}
	result, err = decodeOwnerRuntime(raw, writeTimeout)
	if err != nil {
		return ownerRuntime{}, errOwnerRuntime
	}
	return result, nil
}

func decodeOwnerRuntime(raw []byte, writeTimeout time.Duration) (ownerRuntime, error) {
	var result ownerRuntime
	fields, err := optionalOwnerObject(raw, []string{
		"metadataEnabled", "accountListEnabled", "bookListEnabled", "importSessionGetEnabled",
		"importSessionListEnabled", "importSessionListResponseBytes",
		"accountCreateEnabled", "bookCreateEnabled", "bookDeleteEnabled", "accountDeleteEnabled", "importCreateEnabled",
		"importCreateSettings", "snowflakeNode", "snowflakeTimeout",
		"importArtifactUploadEnabled", "importArtifactUploadSettings", "importArtifactDeleteEnabled",
		"importSessionDeleteEnabled",
		"importValidateEnabled", "importValidateSettings",
		"normalizationArtifactGrantsEnabled", "normalizationArtifactGrantSettings",
		"analysisInputGrantsEnabled", "analysisInputGrantSettings",
	}, "tlsCertificate", "tlsPrivateKey", "keys", "callers",
		"authorityEndpoint", "authorityRootCAs", "authorityCredential", "requestTimeout", "authorityTimeout",
		"maxInFlight", "authorityConnections", "maxConnections")
	if err != nil {
		return result, err
	}
	result.metadataEnabled = true // Preserve the original two-GET file when selectors are absent.
	var importSessionListEnabled bool
	for name, target := range map[string]*bool{
		"metadataEnabled": &result.metadataEnabled, "accountListEnabled": &result.accountListEnabled,
		"bookListEnabled":                    &result.bookListEnabled,
		"accountCreateEnabled":               &result.accountCreateEnabled,
		"bookCreateEnabled":                  &result.bookCreateEnabled,
		"bookDeleteEnabled":                  &result.bookDeleteEnabled,
		"accountDeleteEnabled":               &result.accountDeleteEnabled,
		"importCreateEnabled":                &result.importCreateEnabled,
		"importValidateEnabled":              &result.importValidateEnabled,
		"importSessionGetEnabled":            &result.importSessionGetEnabled,
		"importSessionListEnabled":           &importSessionListEnabled,
		"importArtifactUploadEnabled":        &result.importUploadEnabled,
		"importArtifactDeleteEnabled":        &result.artifactDeleteEnabled,
		"importSessionDeleteEnabled":         &result.sessionDeleteEnabled,
		"normalizationArtifactGrantsEnabled": &result.artifactGrantsEnabled,
		"analysisInputGrantsEnabled":         &result.analysisGrantsEnabled,
	} {
		if value, present := fields[name]; present && json.Unmarshal(value, target) != nil {
			return result, errOwnerRuntime
		}
	}
	listBytes, hasListBudget := fields["importSessionListResponseBytes"]
	if hasListBudget != importSessionListEnabled {
		return result, errOwnerRuntime
	}
	if importSessionListEnabled && (json.Unmarshal(listBytes, &result.importSessionListBytes) != nil ||
		result.importSessionListBytes < 1 || result.importSessionListBytes > importing.MaxSessionListResponseBytes) {
		return result, errOwnerRuntime
	}

	if !result.hasRoute() {
		return result, errOwnerRuntime
	}

	_, hasNode := fields["snowflakeNode"]
	_, hasIDTimeout := fields["snowflakeTimeout"]
	createsEnabled := result.allocatesID()
	if hasNode != createsEnabled || hasIDTimeout != createsEnabled {
		return result, errOwnerRuntime
	}

	text := make(map[string]string)
	for _, name := range []string{"tlsCertificate", "tlsPrivateKey", "authorityEndpoint", "authorityRootCAs",
		"authorityCredential", "requestTimeout", "authorityTimeout"} {
		var value string
		if json.Unmarshal(fields[name], &value) != nil || value == "" {
			return result, errOwnerRuntime
		}
		text[name] = value
	}
	certificate, err := tls.X509KeyPair([]byte(text["tlsCertificate"]), []byte(text["tlsPrivateKey"]))
	if err != nil || len(certificate.Certificate) == 0 {
		return result, errOwnerRuntime
	}
	leaf, err := x509.ParseCertificate(certificate.Certificate[0])
	if err != nil || time.Now().Before(leaf.NotBefore) || !time.Now().Before(leaf.NotAfter) {
		return result, errOwnerRuntime
	}
	result.tls = &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}, Certificates: []tls.Certificate{certificate}}
	result.admission.Now = time.Now
	result.admission.AuthorityEndpoint = text["authorityEndpoint"]
	result.admission.AuthorityRootCAs, err = ownerRootCAs(text["authorityRootCAs"])
	if err != nil {
		return result, err
	}
	result.admission.RequestTimeout, err = time.ParseDuration(text["requestTimeout"])
	if err != nil || result.admission.RequestTimeout <= 0 || result.admission.RequestTimeout >= writeTimeout {
		return result, errOwnerRuntime
	}
	result.admission.AuthorityTimeout, err = time.ParseDuration(text["authorityTimeout"])
	if err != nil || result.admission.AuthorityTimeout <= 0 || result.admission.AuthorityTimeout > result.admission.RequestTimeout {
		return result, errOwnerRuntime
	}
	if createsEnabled {
		var duration string
		if json.Unmarshal(fields["snowflakeNode"], &result.snowflakeNode) != nil ||
			result.snowflakeNode < 0 || result.snowflakeNode > 1023 ||
			json.Unmarshal(fields["snowflakeTimeout"], &duration) != nil {
			return result, errOwnerRuntime
		}
		result.snowflakeTimeout, err = time.ParseDuration(duration)
		if err != nil || result.snowflakeTimeout <= 0 || result.snowflakeTimeout > result.admission.RequestTimeout {
			return result, errOwnerRuntime
		}
	}
	importSettings, hasImportSettings := fields["importCreateSettings"]
	if hasImportSettings != result.importCreateEnabled {
		return result, errOwnerRuntime
	}
	if result.importCreateEnabled {
		result.importCreate, err = decodeImportCreateRuntime(importSettings, result.admission.RequestTimeout)
		if err != nil {
			return result, err
		}
	}
	validateSettings, hasValidateSettings := fields["importValidateSettings"]
	if hasValidateSettings != result.importValidateEnabled {
		return result, errOwnerRuntime
	}
	if hasValidateSettings {
		result.importValidate, err = decodeImportValidateRuntime(validateSettings)
		if err != nil {
			return result, err
		}
	}
	uploadSettings, hasUploadSettings := fields["importArtifactUploadSettings"]
	if hasUploadSettings != result.importUploadEnabled {
		return result, errOwnerRuntime
	}
	if hasUploadSettings {
		result.importUpload, err = decodeImportUploadRuntime(uploadSettings, result.admission.RequestTimeout)
		if err != nil {
			return result, err
		}
	}
	grantSettings, hasGrantSettings := fields["normalizationArtifactGrantSettings"]
	if hasGrantSettings != result.artifactGrantsEnabled {
		return result, errOwnerRuntime
	}
	if hasGrantSettings {
		result.artifactGrants, err = decodeArtifactGrantRuntime(grantSettings)
		if err != nil {
			return result, err
		}
	}
	analysisSettings, hasAnalysisSettings := fields["analysisInputGrantSettings"]
	if hasAnalysisSettings != result.analysisGrantsEnabled {
		return result, errOwnerRuntime
	}
	if hasAnalysisSettings {
		result.analysisGrants, err = decodeAnalysisInputGrantRuntime(analysisSettings)
		if err != nil {
			return result, err
		}
	}
	for name, target := range map[string]*int{"maxInFlight": &result.admission.MaxInFlight,
		"authorityConnections": &result.admission.AuthorityConnections, "maxConnections": &result.maxConnections} {
		if json.Unmarshal(fields[name], target) != nil || *target < 1 || *target > 1024 {
			return result, errOwnerRuntime
		}
	}
	result.admission.Keys, err = ownerKeys(fields["keys"])
	if err != nil {
		return result, err
	}
	result.admission.Callers, err = ownerCallers(fields["callers"])
	if err != nil {
		return result, err
	}
	credential := text["authorityCredential"]
	if !validOwnerCredential(credential) {
		return result, errOwnerRuntime
	}
	for _, caller := range result.admission.Callers {
		if caller.DeleteAccountAllowed && (!result.accountDeleteEnabled || caller.ID != "core-api") {
			return result, errOwnerRuntime
		}
		if caller.DeleteBookAllowed && (!result.bookDeleteEnabled || caller.ID != "core-api") {
			return result, errOwnerRuntime
		}
		if caller.DeleteArtifactAllowed && (!result.artifactDeleteEnabled || caller.ID != "core-api") {
			return result, errOwnerRuntime
		}
		if caller.DeleteImportSessionAllowed && (!result.sessionDeleteEnabled || caller.ID != "core-api") {
			return result, errOwnerRuntime
		}
		if caller.UploadArtifactAllowed && (!result.importUploadEnabled || caller.ID != "core-api") {
			return result, errOwnerRuntime
		}
		if caller.CreateImportAllowed && (!result.importCreateEnabled || caller.ID != "core-api") {
			return result, errOwnerRuntime
		}
		if caller.ValidateImportAllowed && (!result.importValidateEnabled || caller.ID != "core-api") {
			return result, errOwnerRuntime
		}
		if caller.GetImportSessionAllowed && (!result.importSessionGetEnabled || caller.ID != "core-api") {
			return result, errOwnerRuntime
		}
		if caller.ListImportSessionsAllowed && (!importSessionListEnabled || caller.ID != "core-api") {
			return result, errOwnerRuntime
		}
		for _, inbound := range caller.Credentials {
			if credential == inbound {
				return result, errOwnerRuntime
			}
		}
	}
	result.admission.AuthorityCredential = func(ctx context.Context) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return credential, nil
	}
	return result, nil
}

// Optional selectors are still closed, typed, duplicate-free and non-null.
func optionalOwnerObject(raw []byte, optional []string, required ...string) (map[string]json.RawMessage, error) {
	names := append(append([]string(nil), required...), optional...)
	fields, err := strictjson.Object(raw, names...)
	if err != nil {
		return nil, errOwnerRuntime
	}
	for _, name := range required {
		if _, present := fields[name]; !present {
			return nil, errOwnerRuntime
		}
	}
	for _, value := range fields {
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return nil, errOwnerRuntime
		}
	}
	return fields, nil
}

func requiredObject(raw []byte, names ...string) (map[string]json.RawMessage, error) {
	fields, err := strictjson.Object(raw, names...)
	if err != nil || len(fields) != len(names) {
		return nil, errOwnerRuntime
	}
	for _, field := range fields {
		if bytes.Equal(bytes.TrimSpace(field), []byte("null")) {
			return nil, errOwnerRuntime
		}
	}
	return fields, nil
}

func ownerKeys(raw []byte) ([]tradingrecord.OwnerQueryVerificationKey, error) {
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil || len(entries) < 1 || len(entries) > 32 {
		return nil, errOwnerRuntime
	}
	var keys []tradingrecord.OwnerQueryVerificationKey
	for _, entry := range entries {
		fields, err := requiredObject(entry, "issuer", "kid", "publicKey")
		if err != nil {
			return nil, err
		}
		var key tradingrecord.OwnerQueryVerificationKey
		var text string
		if json.Unmarshal(fields["issuer"], &key.Issuer) != nil || json.Unmarshal(fields["kid"], &key.KID) != nil ||
			json.Unmarshal(fields["publicKey"], &text) != nil {
			return nil, errOwnerRuntime
		}
		block, rest := pem.Decode([]byte(text))
		if block == nil || block.Type != "PUBLIC KEY" || len(block.Headers) != 0 || len(bytes.TrimSpace(rest)) != 0 {
			return nil, errOwnerRuntime
		}
		public, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return nil, errOwnerRuntime
		}
		var ok bool
		key.Public, ok = public.(*rsa.PublicKey)
		if !ok {
			return nil, errOwnerRuntime
		}
		keys = append(keys, key)
	}
	return keys, nil
}

func ownerCallers(raw []byte) ([]tradingrecord.OwnerQueryCaller, error) {
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil || len(entries) < 1 || len(entries) > 64 {
		return nil, errOwnerRuntime
	}
	var callers []tradingrecord.OwnerQueryCaller
	for _, entry := range entries {
		fields, err := optionalOwnerObject(entry, []string{
			"listAccountsAllowed", "listBooksAllowed", "createAccountAllowed", "createBookAllowed",
			"deleteBookAllowed", "deleteAccountAllowed", "deleteArtifactAllowed", "deleteImportSessionAllowed",
			"validateImportAllowed", "createImportAllowed", "getImportSessionAllowed", "listImportSessionsAllowed", "uploadArtifactAllowed",
		}, "id", "credentials", "readAllowed")
		if err != nil {
			return nil, err
		}
		var caller tradingrecord.OwnerQueryCaller
		if json.Unmarshal(fields["id"], &caller.ID) != nil || json.Unmarshal(fields["credentials"], &caller.Credentials) != nil ||
			json.Unmarshal(fields["readAllowed"], &caller.ReadAllowed) != nil {
			return nil, errOwnerRuntime
		}
		for name, target := range map[string]*bool{
			"listAccountsAllowed":        &caller.ListAccountsAllowed,
			"listBooksAllowed":           &caller.ListBooksAllowed,
			"createAccountAllowed":       &caller.CreateAccountAllowed,
			"createBookAllowed":          &caller.CreateBookAllowed,
			"deleteBookAllowed":          &caller.DeleteBookAllowed,
			"deleteAccountAllowed":       &caller.DeleteAccountAllowed,
			"deleteArtifactAllowed":      &caller.DeleteArtifactAllowed,
			"deleteImportSessionAllowed": &caller.DeleteImportSessionAllowed,
			"createImportAllowed":        &caller.CreateImportAllowed,
			"validateImportAllowed":      &caller.ValidateImportAllowed,
			"getImportSessionAllowed":    &caller.GetImportSessionAllowed,
			"listImportSessionsAllowed":  &caller.ListImportSessionsAllowed,
			"uploadArtifactAllowed":      &caller.UploadArtifactAllowed,
		} {
			if value, present := fields[name]; present && json.Unmarshal(value, target) != nil {
				return nil, errOwnerRuntime
			}
		}

		callers = append(callers, caller)
	}
	return callers, nil
}

func ownerRootCAs(text string) (*x509.CertPool, error) {
	pool := x509.NewCertPool()
	raw := []byte(text)
	count := 0
	for len(bytes.TrimSpace(raw)) != 0 {
		block, rest := pem.Decode(raw)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 || count >= 32 {
			return nil, errOwnerRuntime
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil || !certificate.IsCA {
			return nil, errOwnerRuntime
		}
		pool.AddCert(certificate)
		raw = rest
		count++
	}
	if count == 0 {
		return nil, errOwnerRuntime
	}
	return pool, nil
}

func validOwnerCredential(value string) bool {
	if len(value) < 43 || len(value) > 128 {
		return false
	}
	for _, c := range value {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}
