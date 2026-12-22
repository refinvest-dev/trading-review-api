package bootstrap

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type importUploadRuntime struct {
	root, storageID, keyFile, keyVersion string
	candidateTTL                         time.Duration
}

func decodeImportUploadRuntime(raw []byte, requestTimeout time.Duration) (importUploadRuntime, error) {
	var result importUploadRuntime
	fields, err := requiredObject(raw, "root", "storageId", "keyFile", "keyVersion", "candidateTTL")
	if err != nil {
		return result, err
	}

	var ttl string
	for name, target := range map[string]*string{
		"root": &result.root, "storageId": &result.storageID, "keyFile": &result.keyFile, "keyVersion": &result.keyVersion, "candidateTTL": &ttl,
	} {
		if json.Unmarshal(fields[name], target) != nil || *target == "" {
			return result, errOwnerRuntime
		}
	}

	if !filepath.IsAbs(result.root) || !filepath.IsAbs(result.keyFile) ||
		strings.ContainsRune(result.root, 0) || strings.ContainsRune(result.keyFile, 0) ||
		strings.TrimSpace(result.keyVersion) != result.keyVersion ||
		utf8.RuneCountInString(result.keyVersion) > 80 || strings.IndexFunc(result.keyVersion, unicode.IsControl) >= 0 {
		return result, errOwnerRuntime
	}
	result.candidateTTL, err = time.ParseDuration(ttl)
	if err != nil || result.candidateTTL < time.Microsecond || result.candidateTTL <= requestTimeout {
		return result, errOwnerRuntime
	}
	return result, nil
}

func prepareImportUploadRuntime(
	ctx context.Context, pool *pgxpool.Pool, runner *database.Runner,
	settings importUploadRuntime, maxInFlight int, nextID func(context.Context) (int64, error), observeCleanup func(error),
) (importartifact.UploadCapabilities, error) {
	if err := ctx.Err(); err != nil {
		return importartifact.UploadCapabilities{}, err
	}
	key, err := readImportUploadKey(settings.keyFile, settings.keyVersion)
	if err != nil {
		return importartifact.UploadCapabilities{}, err
	}
	return importing.PrepareLocalUploader(ctx, pool, runner, settings.storageID, importing.LocalUploadOptions{
		Root: settings.root, MaxConcurrent: maxInFlight, CandidateTTL: settings.candidateTTL, NextID: nextID,
		WrapDEK: key.wrap, UnwrapDEK: key.unwrap, ObserveCleanup: observeCleanup,
	})
}
