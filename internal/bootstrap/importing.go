package bootstrap

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// ImportCreationOptions supplies independent deployment identity and required
// request dependencies. ActualBuilds must not be inferred from approval files.
type ImportCreationOptions struct {
	ActualBuilds       command.PinBuildBindings
	NextID             func(context.Context) (int64, error)
	Now                func() time.Time
	AuthorizeOwner     func(context.Context, string) error
	ReplayProbeTimeout time.Duration
}

// PrepareImportCreator performs explicit file preparation under a bounded
// startup parent, outside any business Tx. It borrows pool/runner and never
// closes them, even on failure. The owner must join requests before pool.Close.
// It mounts no route, starts no job and invokes no ID/clock/authority callback.
func PrepareImportCreator(
	startup context.Context,
	pool *pgxpool.Pool,
	runner *database.Runner,
	pins config.ImportPins,
	options ImportCreationOptions,
) (func(context.Context, command.Command) (command.Result, error), error) {
	if startup == nil {
		return nil, command.ErrUnavailable
	}
	if err := startup.Err(); err != nil {
		return nil, err
	}
	if _, bounded := startup.Deadline(); !bounded {
		return nil, command.ErrUnavailable
	}
	if pool == nil || runner == nil || options.NextID == nil || options.Now == nil ||
		options.AuthorizeOwner == nil || options.ReplayProbeTimeout <= 0 || pins.Validate() != nil {
		return nil, command.ErrUnavailable
	}

	resolve, err := prepareImportPinResolver(startup, pins, options.ActualBuilds)
	if err != nil {
		return nil, err
	}

	create, err := importing.NewCreator(pool, runner, importing.CreationOptions{
		NextID:             options.NextID,
		Now:                options.Now,
		AuthorizeOwner:     options.AuthorizeOwner,
		ReplayProbeTimeout: options.ReplayProbeTimeout,
		ResolvePins:        resolve,
	})
	if err := startup.Err(); err != nil {
		return nil, err
	}
	return create, err
}

func prepareImportPinResolver(startup context.Context, pins config.ImportPins, builds command.PinBuildBindings) (func(context.Context, *string) (command.PinProfile, error), error) {
	prepare, cancel := context.WithTimeout(startup, pins.PrepareTimeout)
	defer cancel()

	resolve, err := importing.NewInstalledPinResolver(prepare, importing.PinInstallationOptions{
		ArtifactDirectory: pins.ArtifactDirectory,
		ApprovalFile:      pins.ApprovalFile,
		ReleaseSHA256:     pins.ExpectedReleaseSHA256,
		ActualBuilds:      builds,
	})
	if cause := prepare.Err(); cause != nil {
		return nil, cause
	}
	return resolve, err
}
