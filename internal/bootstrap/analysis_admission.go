package bootstrap

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/admission"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	recordadmission "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisadmission"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

const maxVersionSetBytes = 64 << 10

var errAnalysisVersionSet = errors.New("analysis version set file is unavailable")

// NewAnalysisAdmission composes the in-process capability. Main does not call it: Account, Book and
// ImportSession deletion do not yet purge Analysis Runs, which ADR-102 requires before admission opens.
func NewAnalysisAdmission(
	pool *pgxpool.Pool,
	runner *database.Runner,
	settings config.AnalysisAdmission,
	nextID func(context.Context) (int64, error),
) (contract.Admit, error) {
	if pool == nil || runner == nil || nextID == nil {
		return nil, contract.ErrUnavailable
	}
	versionSet, err := readVersionSet(settings.VersionSetFile)
	if err != nil {
		return nil, err
	}

	return admission.New(admission.Options{
		Pool:   pool,
		Runner: runner,
		BindSource: func(scope *database.Scope) record.LockSource {
			return recordadmission.Bind(pool, scope)
		},
		BindTrades: func(scope *database.Scope) record.CountTrades {
			return recordadmission.BindTrades(pool, scope)
		},
		NextRunID: nextID,
		Settings: admission.Settings{
			VersionSet:              versionSet,
			TimezoneDatabaseVersion: settings.TimezoneDatabaseVersion,
			PreparationTimeout:      settings.PreparationTimeout,
			MaxTrades:               settings.MaxTrades,
		},
	})
}

// readVersionSet reads one bounded regular file. Errors name neither the path nor the content.
func readVersionSet(path string) ([]byte, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, errAnalysisVersionSet
	}
	defer root.Close()

	info, err := root.Lstat(filepath.Base(path))
	if err != nil || !info.Mode().IsRegular() {
		return nil, errAnalysisVersionSet
	}
	file, err := root.Open(filepath.Base(path))
	if err != nil {
		return nil, errAnalysisVersionSet
	}
	raw, readErr := io.ReadAll(io.LimitReader(file, maxVersionSetBytes+1))
	if closeErr := file.Close(); readErr != nil || closeErr != nil || len(raw) > maxVersionSetBytes {
		return nil, errAnalysisVersionSet
	}

	return raw, nil
}
