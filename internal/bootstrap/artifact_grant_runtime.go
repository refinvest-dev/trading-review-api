package bootstrap

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// artifactGrantRuntime configures the single-read download Compute performs. It must match the Worker that
// issues the grants.
type artifactGrantRuntime struct {
	root, storageID, keyFile, keyVersion string
	secretFile, baseURL                  string
	maxConcurrent                        int
	downloadTimeout                      time.Duration
}

func decodeArtifactGrantRuntime(raw []byte) (artifactGrantRuntime, error) {
	var result artifactGrantRuntime
	fields, err := requiredObject(raw, "root", "storageId", "keyFile", "keyVersion", "secretFile", "baseURL",
		"maxConcurrent", "downloadTimeout")
	if err != nil {
		return result, err
	}

	var timeout string
	for name, target := range map[string]*string{
		"root": &result.root, "storageId": &result.storageID, "keyFile": &result.keyFile,
		"keyVersion": &result.keyVersion, "secretFile": &result.secretFile, "baseURL": &result.baseURL,
		"downloadTimeout": &timeout,
	} {
		if json.Unmarshal(fields[name], target) != nil || *target == "" {
			return result, errOwnerRuntime
		}
	}
	for _, path := range []string{result.root, result.keyFile, result.secretFile} {
		if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
			return result, errOwnerRuntime
		}
	}
	if utf8.RuneCountInString(result.keyVersion) > 80 ||
		json.Unmarshal(fields["maxConcurrent"], &result.maxConcurrent) != nil ||
		result.maxConcurrent < 1 || result.maxConcurrent > 64 {
		return result, errOwnerRuntime
	}
	result.downloadTimeout, err = time.ParseDuration(timeout)
	if err != nil || result.downloadTimeout <= 0 || result.downloadTimeout > 10*time.Minute {
		return result, errOwnerRuntime
	}
	return result, nil
}

// prepareArtifactGrantRoute serves the redemption path in front of next. The grant token in the path is the
// only credential there; every other request reaches next unchanged.
func prepareArtifactGrantRoute(
	ctx context.Context, pool *pgxpool.Pool, runner *database.Runner, settings artifactGrantRuntime,
	next http.Handler,
) (http.Handler, func() error, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	key, err := readImportUploadKey(settings.keyFile, settings.keyVersion)
	if err != nil {
		return nil, nil, err
	}
	secret, err := readSecretFile(settings.secretFile)
	if err != nil {
		return nil, nil, err
	}
	defer clear(secret)

	grants, err := normalization.NewGrants(pool, runner, normalization.GrantOptions{
		Root: settings.root, StorageID: settings.storageID, MaxConcurrent: settings.maxConcurrent,
		UnwrapDEK: key.unwrap, TokenSecret: secret, BaseURL: settings.baseURL, RequestTimeout: settings.downloadTimeout,
	})
	if err != nil {
		return nil, nil, errOwnerRuntime
	}

	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if strings.HasPrefix(request.URL.Path, artifactgrant.RedemptionPath) {
			grants.Redemption.ServeHTTP(w, request)
			return
		}
		next.ServeHTTP(w, request)
	}), grants.Close, nil
}
