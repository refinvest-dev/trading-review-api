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
	"slices"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ledgerread"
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
	importRetryEnabled      bool
	importUploadEnabled     bool
	artifactDeleteEnabled   bool
	sessionDeleteEnabled    bool
	importSessionGetEnabled bool
	importSessionListBytes  int
	artifactGrantsEnabled   bool
	artifactGrants          artifactGrantRuntime
	analysisGrantsEnabled   bool
	analysisGrants          AnalysisInputGrantSettings
	analysisReadEnabled     bool
	analysisAdmitEnabled    bool
	importCreate            importCreateRuntime
	importValidate          importValidateRuntime
	importUpload            importUploadRuntime
	snowflakeNode           int64
	snowflakeTimeout        time.Duration
	tls                     *tls.Config
	admission               tradingrecord.OwnerQueryAdmissionOptions
	maxConnections          int

	ledgerRevisionGetEnabled bool
	ledgerRevisionListBytes  int
}

func (s ownerRuntime) hasRoute() bool {
	return s.metadataEnabled || s.accountListEnabled || s.bookListEnabled ||
		s.accountCreateEnabled || s.bookCreateEnabled || s.bookDeleteEnabled || s.accountDeleteEnabled || s.importCreateEnabled || s.importSessionGetEnabled ||
		s.importValidateEnabled || s.importUploadEnabled || s.artifactDeleteEnabled || s.sessionDeleteEnabled ||
		s.importSessionListBytes > 0 || s.ledgerRevisionGetEnabled || s.ledgerRevisionListBytes > 0 || s.analysisReadEnabled
}

func (s ownerRuntime) allocatesID() bool {
	return s.accountCreateEnabled || s.bookCreateEnabled || s.bookDeleteEnabled || s.accountDeleteEnabled || s.importCreateEnabled || s.importUploadEnabled ||
		s.artifactDeleteEnabled || s.sessionDeleteEnabled || s.analysisAdmitEnabled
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
	fields, err := ownerRuntimeFields(raw)
	if err != nil {
		return result, err
	}

	if err := decodeOwnerOperations(fields, &result); err != nil {
		return result, err
	}
	if result.tls, err = decodeOwnerTLS(fields); err != nil {
		return result, err
	}
	if err := decodeOwnerTimeouts(fields, writeTimeout, &result); err != nil {
		return result, err
	}
	if err := decodeOwnerFeatures(fields, &result); err != nil {
		return result, err
	}
	if err := decodeOwnerTrust(fields, &result); err != nil {
		return result, err
	}

	return result, checkOwnerPermissions(result)
}

func ownerRuntimeFields(raw []byte) (map[string]json.RawMessage, error) {
	return optionalOwnerObject(raw, []string{
		"metadataEnabled", "accountListEnabled", "bookListEnabled", "importSessionGetEnabled",
		"importSessionListEnabled", "importSessionListResponseBytes",
		"ledgerRevisionGetEnabled", "ledgerRevisionListEnabled", "ledgerRevisionListResponseBytes",
		"accountCreateEnabled", "bookCreateEnabled", "bookDeleteEnabled", "accountDeleteEnabled", "importCreateEnabled",
		"importCreateSettings", "snowflakeNode", "snowflakeTimeout",
		"importArtifactUploadEnabled", "importArtifactUploadSettings", "importArtifactDeleteEnabled",
		"importSessionDeleteEnabled",
		"importValidateEnabled", "importValidateSettings", "importRetryEnabled",
		"normalizationArtifactGrantsEnabled", "normalizationArtifactGrantSettings",
		"analysisInputGrantsEnabled", "analysisInputGrantSettings",
		"analysisReadEnabled", "analysisAdmissionEnabled",
	}, "tlsCertificate", "tlsPrivateKey", "keys", "callers",
		"authorityEndpoint", "authorityRootCAs", "authorityCredential", "requestTimeout", "authorityTimeout",
		"maxInFlight", "authorityConnections", "maxConnections")
}

func decodeOwnerOperations(fields map[string]json.RawMessage, result *ownerRuntime) error {
	result.metadataEnabled = true // Preserve the original two-GET file when selectors are absent.
	var importSessionListEnabled, ledgerRevisionListEnabled bool
	for name, target := range map[string]*bool{
		"metadataEnabled": &result.metadataEnabled, "accountListEnabled": &result.accountListEnabled,
		"bookListEnabled":                    &result.bookListEnabled,
		"accountCreateEnabled":               &result.accountCreateEnabled,
		"bookCreateEnabled":                  &result.bookCreateEnabled,
		"bookDeleteEnabled":                  &result.bookDeleteEnabled,
		"accountDeleteEnabled":               &result.accountDeleteEnabled,
		"importCreateEnabled":                &result.importCreateEnabled,
		"importValidateEnabled":              &result.importValidateEnabled,
		"importRetryEnabled":                 &result.importRetryEnabled,
		"importSessionGetEnabled":            &result.importSessionGetEnabled,
		"importSessionListEnabled":           &importSessionListEnabled,
		"ledgerRevisionGetEnabled":           &result.ledgerRevisionGetEnabled,
		"ledgerRevisionListEnabled":          &ledgerRevisionListEnabled,
		"importArtifactUploadEnabled":        &result.importUploadEnabled,
		"importArtifactDeleteEnabled":        &result.artifactDeleteEnabled,
		"importSessionDeleteEnabled":         &result.sessionDeleteEnabled,
		"normalizationArtifactGrantsEnabled": &result.artifactGrantsEnabled,
		"analysisInputGrantsEnabled":         &result.analysisGrantsEnabled,
		"analysisReadEnabled":                &result.analysisReadEnabled,
		"analysisAdmissionEnabled":           &result.analysisAdmitEnabled,
	} {
		if value, present := fields[name]; present && json.Unmarshal(value, target) != nil {
			return errOwnerRuntime
		}
	}

	var err error
	result.importSessionListBytes, err = ownerListBudget(fields, "importSessionListResponseBytes",
		importSessionListEnabled, importing.MaxSessionListResponseBytes)
	if err != nil {
		return err
	}
	result.ledgerRevisionListBytes, err = ownerListBudget(fields, "ledgerRevisionListResponseBytes",
		ledgerRevisionListEnabled, ledgerread.MaxListResponseBytes)
	if err != nil {
		return err
	}

	// ADR-106 does not open admission while its Runs and results cannot be read.
	if result.analysisAdmitEnabled && !result.analysisReadEnabled {
		return errOwnerRuntime
	}
	// ADR-110 opens a retry only with validation, whose settings and catalog it uses.
	if result.importRetryEnabled && !result.importValidateEnabled {
		return errOwnerRuntime
	}
	if !result.hasRoute() {
		return errOwnerRuntime
	}
	return nil
}

// ownerListBudget reads the response limit of a list, which is present exactly when the list is enabled.
func ownerListBudget(fields map[string]json.RawMessage, name string, enabled bool, maximum int) (int, error) {
	return decodeOwnerFeature(fields, name, enabled, func(raw []byte) (int, error) {
		var limit int
		if json.Unmarshal(raw, &limit) != nil || limit < 1 || limit > maximum {
			return 0, errOwnerRuntime
		}
		return limit, nil
	})
}

func decodeOwnerTLS(fields map[string]json.RawMessage) (*tls.Config, error) {
	chain, err := ownerText(fields, "tlsCertificate")
	if err != nil {
		return nil, err
	}
	key, err := ownerText(fields, "tlsPrivateKey")
	if err != nil {
		return nil, err
	}

	certificate, err := tls.X509KeyPair([]byte(chain), []byte(key))
	if err != nil || len(certificate.Certificate) == 0 {
		return nil, errOwnerRuntime
	}
	leaf, err := x509.ParseCertificate(certificate.Certificate[0])
	if err != nil || time.Now().Before(leaf.NotBefore) || !time.Now().Before(leaf.NotAfter) {
		return nil, errOwnerRuntime
	}

	return &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}, Certificates: []tls.Certificate{certificate}}, nil
}

// decodeOwnerTimeouts also reads the Snowflake node, which is set exactly when an operation creates an ID.
func decodeOwnerTimeouts(fields map[string]json.RawMessage, writeTimeout time.Duration, result *ownerRuntime) error {
	request, err := ownerDuration(fields, "requestTimeout")
	if err != nil || request >= writeTimeout {
		return errOwnerRuntime
	}
	authority, err := ownerDuration(fields, "authorityTimeout")
	if err != nil || authority > request {
		return errOwnerRuntime
	}
	result.admission.RequestTimeout, result.admission.AuthorityTimeout = request, authority

	node, hasNode := fields["snowflakeNode"]
	_, hasIDTimeout := fields["snowflakeTimeout"]
	if hasNode != result.allocatesID() || hasIDTimeout != result.allocatesID() {
		return errOwnerRuntime
	}
	if !result.allocatesID() {
		return nil
	}
	if json.Unmarshal(node, &result.snowflakeNode) != nil || result.snowflakeNode < 0 || result.snowflakeNode > 1023 {
		return errOwnerRuntime
	}
	result.snowflakeTimeout, err = ownerDuration(fields, "snowflakeTimeout")
	if err != nil || result.snowflakeTimeout > request {
		return errOwnerRuntime
	}
	return nil
}

func decodeOwnerFeatures(fields map[string]json.RawMessage, result *ownerRuntime) error {
	var err error
	result.importCreate, err = decodeOwnerFeature(fields, "importCreateSettings", result.importCreateEnabled,
		func(raw []byte) (importCreateRuntime, error) {
			return decodeImportCreateRuntime(raw, result.admission.RequestTimeout)
		})
	if err != nil {
		return err
	}
	result.importValidate, err = decodeOwnerFeature(fields, "importValidateSettings", result.importValidateEnabled,
		decodeImportValidateRuntime)
	if err != nil {
		return err
	}
	result.importUpload, err = decodeOwnerFeature(fields, "importArtifactUploadSettings", result.importUploadEnabled,
		func(raw []byte) (importUploadRuntime, error) {
			return decodeImportUploadRuntime(raw, result.admission.RequestTimeout)
		})
	if err != nil {
		return err
	}
	result.artifactGrants, err = decodeOwnerFeature(fields, "normalizationArtifactGrantSettings", result.artifactGrantsEnabled,
		decodeArtifactGrantRuntime)
	if err != nil {
		return err
	}
	result.analysisGrants, err = decodeOwnerFeature(fields, "analysisInputGrantSettings", result.analysisGrantsEnabled,
		decodeAnalysisInputGrantRuntime)
	return err
}

// decodeOwnerFeature reads the settings of one feature, which are present exactly when it is enabled.
func decodeOwnerFeature[T any](
	fields map[string]json.RawMessage, name string, enabled bool, decode func([]byte) (T, error),
) (T, error) {
	var none T
	raw, present := fields[name]
	if present != enabled {
		return none, errOwnerRuntime
	}
	if !enabled {
		return none, nil
	}
	return decode(raw)
}

func decodeOwnerTrust(fields map[string]json.RawMessage, result *ownerRuntime) error {
	admission := &result.admission
	admission.Now = time.Now
	for name, target := range map[string]*int{"maxInFlight": &admission.MaxInFlight,
		"authorityConnections": &admission.AuthorityConnections, "maxConnections": &result.maxConnections} {
		if json.Unmarshal(fields[name], target) != nil || *target < 1 || *target > 1024 {
			return errOwnerRuntime
		}
	}

	var err error
	if admission.AuthorityEndpoint, err = ownerText(fields, "authorityEndpoint"); err != nil {
		return err
	}
	roots, err := ownerText(fields, "authorityRootCAs")
	if err != nil {
		return err
	}
	if admission.AuthorityRootCAs, err = ownerRootCAs(roots); err != nil {
		return err
	}
	if admission.Keys, err = ownerKeys(fields["keys"]); err != nil {
		return err
	}
	if admission.Callers, err = ownerCallers(fields["callers"]); err != nil {
		return err
	}
	admission.AuthorityCredential, err = ownerAuthorityCredential(fields, admission.Callers)
	return err
}

// ownerAuthorityCredential refuses a credential that a caller also uses.
func ownerAuthorityCredential(
	fields map[string]json.RawMessage, callers []tradingrecord.OwnerQueryCaller,
) (func(context.Context) (string, error), error) {
	credential, err := ownerText(fields, "authorityCredential")
	if err != nil || !validOwnerCredential(credential) {
		return nil, errOwnerRuntime
	}
	for _, caller := range callers {
		if slices.Contains(caller.Credentials, credential) {
			return nil, errOwnerRuntime
		}
	}

	return func(ctx context.Context) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return credential, nil
	}, nil
}

// ownerCorePermissions are held only by core-api and only while their operation is enabled.
// The other permissions are checked only when the Gate is built.
var ownerCorePermissions = []struct {
	granted func(tradingrecord.OwnerQueryCaller) bool
	enabled func(ownerRuntime) bool
}{
	{func(c tradingrecord.OwnerQueryCaller) bool { return c.DeleteAccountAllowed }, func(r ownerRuntime) bool { return r.accountDeleteEnabled }},
	{func(c tradingrecord.OwnerQueryCaller) bool { return c.DeleteBookAllowed }, func(r ownerRuntime) bool { return r.bookDeleteEnabled }},
	{func(c tradingrecord.OwnerQueryCaller) bool { return c.DeleteArtifactAllowed }, func(r ownerRuntime) bool { return r.artifactDeleteEnabled }},
	{func(c tradingrecord.OwnerQueryCaller) bool { return c.DeleteImportSessionAllowed }, func(r ownerRuntime) bool { return r.sessionDeleteEnabled }},
	{func(c tradingrecord.OwnerQueryCaller) bool { return c.UploadArtifactAllowed }, func(r ownerRuntime) bool { return r.importUploadEnabled }},
	{func(c tradingrecord.OwnerQueryCaller) bool { return c.CreateImportAllowed }, func(r ownerRuntime) bool { return r.importCreateEnabled }},
	{func(c tradingrecord.OwnerQueryCaller) bool { return c.ValidateImportAllowed }, func(r ownerRuntime) bool { return r.importValidateEnabled }},
	{func(c tradingrecord.OwnerQueryCaller) bool { return c.RetryImportAllowed }, func(r ownerRuntime) bool { return r.importRetryEnabled }},
	{func(c tradingrecord.OwnerQueryCaller) bool { return c.GetImportSessionAllowed }, func(r ownerRuntime) bool { return r.importSessionGetEnabled }},
	{func(c tradingrecord.OwnerQueryCaller) bool { return c.ListImportSessionsAllowed }, func(r ownerRuntime) bool { return r.importSessionListBytes > 0 }},
	{func(c tradingrecord.OwnerQueryCaller) bool { return c.GetLedgerRevisionAllowed }, func(r ownerRuntime) bool { return r.ledgerRevisionGetEnabled }},
	{func(c tradingrecord.OwnerQueryCaller) bool { return c.ListLedgerRevisionsAllowed }, func(r ownerRuntime) bool { return r.ledgerRevisionListBytes > 0 }},
	{func(c tradingrecord.OwnerQueryCaller) bool { return c.AdmitAnalysisAllowed }, func(r ownerRuntime) bool { return r.analysisAdmitEnabled }},
	{readsAnalysis, func(r ownerRuntime) bool { return r.analysisReadEnabled }},
}

func readsAnalysis(c tradingrecord.OwnerQueryCaller) bool {
	return c.GetAnalysisRunAllowed || c.ListAnalysisRunsAllowed || c.GetAnalysisReviewAllowed || c.GetAnalysisMetricAllowed ||
		c.ListAnalysisUnitsAllowed || c.GetAnalysisUnitAllowed || c.ListAnalysisPairsAllowed ||
		c.GetAnalysisUnitEvidenceAllowed
}

func checkOwnerPermissions(result ownerRuntime) error {
	for _, caller := range result.admission.Callers {
		for _, permission := range ownerCorePermissions {
			if permission.granted(caller) && (!permission.enabled(result) || caller.ID != "core-api") {
				return errOwnerRuntime
			}
		}
	}
	return nil
}

func ownerText(fields map[string]json.RawMessage, name string) (string, error) {
	var value string
	if json.Unmarshal(fields[name], &value) != nil || value == "" {
		return "", errOwnerRuntime
	}
	return value, nil
}

func ownerDuration(fields map[string]json.RawMessage, name string) (time.Duration, error) {
	text, err := ownerText(fields, name)
	if err != nil {
		return 0, err
	}
	value, err := time.ParseDuration(text)
	if err != nil || value <= 0 {
		return 0, errOwnerRuntime
	}
	return value, nil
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
			"validateImportAllowed", "retryImportAllowed", "createImportAllowed", "getImportSessionAllowed", "listImportSessionsAllowed", "uploadArtifactAllowed",
			"getLedgerRevisionAllowed", "listLedgerRevisionsAllowed",
			"admitAnalysisAllowed", "getAnalysisRunAllowed", "listAnalysisRunsAllowed", "getAnalysisReviewAllowed",
			"getAnalysisMetricAllowed", "listAnalysisUnitsAllowed", "getAnalysisUnitAllowed", "listAnalysisPairsAllowed",
			"getAnalysisUnitEvidenceAllowed",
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
			"retryImportAllowed":         &caller.RetryImportAllowed,
			"getImportSessionAllowed":    &caller.GetImportSessionAllowed,
			"listImportSessionsAllowed":  &caller.ListImportSessionsAllowed,
			"uploadArtifactAllowed":      &caller.UploadArtifactAllowed,
			"getLedgerRevisionAllowed":   &caller.GetLedgerRevisionAllowed,
			"listLedgerRevisionsAllowed": &caller.ListLedgerRevisionsAllowed,
			"admitAnalysisAllowed":       &caller.AdmitAnalysisAllowed,
			"getAnalysisRunAllowed":      &caller.GetAnalysisRunAllowed,
			"listAnalysisRunsAllowed":    &caller.ListAnalysisRunsAllowed,
			"getAnalysisReviewAllowed":   &caller.GetAnalysisReviewAllowed,
			"getAnalysisMetricAllowed":   &caller.GetAnalysisMetricAllowed,
			"listAnalysisUnitsAllowed":   &caller.ListAnalysisUnitsAllowed,
			"getAnalysisUnitAllowed":     &caller.GetAnalysisUnitAllowed,
			"listAnalysisPairsAllowed":   &caller.ListAnalysisPairsAllowed,

			"getAnalysisUnitEvidenceAllowed": &caller.GetAnalysisUnitEvidenceAllowed,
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
