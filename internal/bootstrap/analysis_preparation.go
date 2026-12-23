package bootstrap

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/preparation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/input"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	recordadmission "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisadmission"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// AnalysisPreparationSettings are explicit values. No environment variable or runtime file supplies them
// until a Worker mode exists.
type AnalysisPreparationSettings struct {
	// Root is the Go-owned directory of analysis input files.
	Root string
	// WorkspaceRoot is the lock and deletion marker root that Book deletion uses.
	WorkspaceRoot string
	// KeyFile holds the 32-byte key that wraps each file's data key, and KeyVersion names it.
	KeyFile    string
	KeyVersion string
	// MaxBytes and MaxConcurrent take the feature's defaults when zero.
	MaxBytes      int64
	MaxConcurrent int
}

// NewAnalysisPreparation composes the in-process capability. Main does not call it: deletion does not yet
// remove the files and bindings it creates.
func NewAnalysisPreparation(
	pool *pgxpool.Pool,
	runner *database.Runner,
	settings AnalysisPreparationSettings,
) (*preparation.Preparation, func(), error) {
	if pool == nil || runner == nil || settings.KeyVersion == "" {
		return nil, nil, contract.ErrUnavailable
	}

	module, err := tradingrecord.New(pool)
	if err != nil {
		return nil, nil, contract.ErrUnavailable
	}
	revisions, err := module.NewAnalyticsRevisionReader(runner)
	if err != nil {
		return nil, nil, contract.ErrUnavailable
	}
	build, err := input.NewBuilder(revisions, input.Options{})
	if err != nil {
		return nil, nil, contract.ErrUnavailable
	}
	key, err := readImportUploadKey(settings.KeyFile, settings.KeyVersion)
	if err != nil {
		return nil, nil, contract.ErrUnavailable
	}
	guard, releaseGuard, err := tradingrecord.OpenRevisionFileGuard(settings.WorkspaceRoot)
	if err != nil {
		return nil, nil, contract.ErrUnavailable
	}

	capability, err := preparation.New(preparation.Options{
		Pool:   pool,
		Runner: runner,
		BindSource: func(scope *database.Scope) record.LockSource {
			return recordadmission.Bind(pool, scope)
		},
		Build:         build,
		Guard:         guard,
		Root:          settings.Root,
		WrapDEK:       key.wrapDataKey,
		UnwrapDEK:     key.unwrapDataKey,
		MaxBytes:      settings.MaxBytes,
		MaxConcurrent: settings.MaxConcurrent,
	})
	if err != nil {
		releaseGuard()
		return nil, nil, err
	}

	return capability, func() {
		capability.Close()
		releaseGuard()
	}, nil
}

// wrapDataKey seals a data key with nonce || ciphertext || tag, bound to the context that names its file.
func (key importUploadKey) wrapDataKey(ctx context.Context, name string, dek []byte) (string, []byte, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	if name == "" || len(dek) != uploadKeyBytes {
		return "", nil, contract.ErrUnavailable
	}

	return key.version, key.aead.Seal(nil, nil, dek, []byte(name)), nil
}

func (key importUploadKey) unwrapDataKey(ctx context.Context, name, version string, wrapped []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if name == "" || version != key.version || len(wrapped) != uploadKeyBytes+key.aead.Overhead() {
		return nil, contract.ErrUnavailable
	}
	dek, err := key.aead.Open(nil, nil, wrapped, []byte(name))
	if err != nil {
		return nil, contract.ErrUnavailable
	}

	return dek, nil
}
