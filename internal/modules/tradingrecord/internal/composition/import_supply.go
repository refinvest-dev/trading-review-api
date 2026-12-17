package composition

import (
	"context"
	"errors"
	"io"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/importpins"
)

// NewImportPinResolver performs explicit bounded preparation, not server startup.
func NewImportPinResolver(
	ctx context.Context,
	releaseSHA256 string,
	inventory []string,
	open func(context.Context, string) (io.ReadCloser, error),
	builds command.PinBuildBindings,
	verify func(context.Context, command.PinSupportBinding) error,
) (func(context.Context, *string) (command.PinProfile, error), error) {
	provider, err := importpins.LoadProvider(ctx, inventory, open, importpins.SupplyTrust{
		ReleaseSHA256: releaseSHA256, Builds: builds, VerifySupport: verify,
	})
	return importPinResolver(provider, err)
}

func importPinResolver(provider *importpins.Provider, err error) (func(context.Context, *string) (command.PinProfile, error), error) {
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, context.Canceled
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, context.DeadlineExceeded
		}
		return nil, command.ErrUnavailable
	}
	return provider.Resolve, nil
}

// NewInstalledImportPinResolver prepares local files without activating a role.
func NewInstalledImportPinResolver(ctx context.Context, directory, approvalFile, releaseSHA string,
	actual command.PinBuildBindings,
) (func(context.Context, *string) (command.PinProfile, error), error) {
	provider, err := importpins.LoadInstalledProvider(ctx, importpins.Installation{
		ArtifactDirectory: directory, ApprovalFile: approvalFile, ReleaseSHA256: releaseSHA, ActualBuilds: actual,
	})
	return importPinResolver(provider, err)
}

// ImportPinCatalog is one immutable release seen from two sides: Resolve selects a profile for a new
// Session, and Supports answers whether the release holds exactly a stored profile.
type ImportPinCatalog struct {
	Resolve  func(context.Context, *string) (command.PinProfile, error)
	Supports func(command.PinProfile) bool
}

// NewInstalledImportPinCatalog prepares local files like NewInstalledImportPinResolver and keeps the
// Provider's exact-support answer, which the validation admission uses for a stored pin.
func NewInstalledImportPinCatalog(ctx context.Context, directory, approvalFile, releaseSHA string,
	actual command.PinBuildBindings,
) (ImportPinCatalog, error) {
	provider, err := importpins.LoadInstalledProvider(ctx, importpins.Installation{
		ArtifactDirectory: directory, ApprovalFile: approvalFile, ReleaseSHA256: releaseSHA, ActualBuilds: actual,
	})
	resolve, err := importPinResolver(provider, err)
	if err != nil {
		return ImportPinCatalog{}, err
	}

	return ImportPinCatalog{Resolve: resolve, Supports: provider.SupportsProfile}, nil
}
