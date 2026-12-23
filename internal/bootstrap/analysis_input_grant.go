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
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation"
	recordadmission "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisadmission"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// AnalysisInputGrantSettings configures the single-read download Compute performs on the input files of an
// analysis. The API process that redeems and the Worker that issues must use the same values.
type AnalysisInputGrantSettings struct {
	// Root and the key that wraps each file's data key are those of the preparation.
	Root       string
	KeyFile    string
	KeyVersion string
	// SecretFile holds the 32-byte token secret of analysis input grants.
	SecretFile      string
	BaseURL         string
	MaxConcurrent   int
	DownloadTimeout time.Duration
}

// NewAnalysisInputGrants composes issuance and redemption. It mounts no route.
func NewAnalysisInputGrants(
	pool *pgxpool.Pool,
	runner *database.Runner,
	settings AnalysisInputGrantSettings,
) (*preparation.Grants, error) {
	if pool == nil || runner == nil || settings.KeyVersion == "" {
		return nil, inputgrant.ErrInvalidArgument
	}
	key, err := readImportUploadKey(settings.KeyFile, settings.KeyVersion)
	if err != nil {
		return nil, inputgrant.ErrInvalidArgument
	}
	secret, err := readSecretFile(settings.SecretFile)
	if err != nil {
		return nil, inputgrant.ErrInvalidArgument
	}
	defer clear(secret)

	return preparation.NewGrants(preparation.GrantOptions{
		Pool:   pool,
		Runner: runner,
		BindSource: func(scope *database.Scope) record.LockSource {
			return recordadmission.Bind(pool, scope)
		},
		Root:           settings.Root,
		UnwrapDEK:      key.unwrapDataKey,
		TokenSecret:    secret,
		BaseURL:        settings.BaseURL,
		MaxConcurrent:  settings.MaxConcurrent,
		RequestTimeout: settings.DownloadTimeout,
	})
}

func decodeAnalysisInputGrantRuntime(raw []byte) (AnalysisInputGrantSettings, error) {
	var result AnalysisInputGrantSettings
	fields, err := requiredObject(raw, "root", "keyFile", "keyVersion", "secretFile", "baseURL",
		"maxConcurrent", "downloadTimeout")
	if err != nil {
		return result, err
	}

	var timeout string
	for name, target := range map[string]*string{
		"root": &result.Root, "keyFile": &result.KeyFile, "keyVersion": &result.KeyVersion,
		"secretFile": &result.SecretFile, "baseURL": &result.BaseURL, "downloadTimeout": &timeout,
	} {
		if json.Unmarshal(fields[name], target) != nil || *target == "" {
			return result, errOwnerRuntime
		}
	}
	for _, path := range []string{result.Root, result.KeyFile, result.SecretFile} {
		if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
			return result, errOwnerRuntime
		}
	}
	if utf8.RuneCountInString(result.KeyVersion) > 80 ||
		json.Unmarshal(fields["maxConcurrent"], &result.MaxConcurrent) != nil ||
		result.MaxConcurrent < 1 || result.MaxConcurrent > 64 {
		return result, errOwnerRuntime
	}
	result.DownloadTimeout, err = time.ParseDuration(timeout)
	if err != nil || result.DownloadTimeout <= 0 || result.DownloadTimeout > 10*time.Minute {
		return result, errOwnerRuntime
	}

	return result, nil
}

// prepareAnalysisInputGrantRoute serves the redemption path in front of next. The grant token in the path is
// the only credential there; every other request reaches next unchanged.
func prepareAnalysisInputGrantRoute(
	ctx context.Context, pool *pgxpool.Pool, runner *database.Runner, settings AnalysisInputGrantSettings,
	next http.Handler,
) (http.Handler, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	grants, err := NewAnalysisInputGrants(pool, runner, settings)
	if err != nil {
		return nil, nil, errOwnerRuntime
	}

	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if strings.HasPrefix(request.URL.Path, inputgrant.RedemptionPath) {
			grants.Redemption.ServeHTTP(w, request)
			return
		}
		next.ServeHTTP(w, request)
	}), grants.Close, nil
}
