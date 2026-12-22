package importing

import (
	"context"
	"errors"
	"io"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/importpins"
)

// PinSupplyOptions is supplied by protected deployment composition.
// OpenArtifact must honor ctx during Open/Read and release its resource on Close.
// VerifySupport must check an independently verified report for the exact tuple.
type PinSupplyOptions struct {
	ReleaseSHA256 string
	Inventory     []string
	OpenArtifact  func(context.Context, string) (io.ReadCloser, error)
	ActualBuilds  command.PinBuildBindings
	VerifySupport func(context.Context, command.PinSupportBinding) error
}

// NewPinResolver prepares one immutable release under a finite ctx deadline.
// It installs no runtime route, file path, environment setting or default trust.
func NewPinResolver(ctx context.Context, options PinSupplyOptions) (func(context.Context, *string) (command.PinProfile, error), error) {
	provider, err := importpins.LoadProvider(ctx, options.Inventory, options.OpenArtifact, importpins.SupplyTrust{
		ReleaseSHA256: options.ReleaseSHA256, Builds: options.ActualBuilds, VerifySupport: options.VerifySupport,
	})
	return pinResolver(provider, err)
}

func pinResolver(provider *importpins.Provider, err error) (func(context.Context, *string) (command.PinProfile, error), error) {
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

// PinInstallationOptions locates protected deployment files. ActualBuilds
// must come from independent deployment measurement, not from those files.
type PinInstallationOptions struct {
	ArtifactDirectory string
	ApprovalFile      string
	ReleaseSHA256     string
	ActualBuilds      command.PinBuildBindings
}

// NewInstalledPinResolver reads and closes one immutable local supply.
// It installs no environment setting, startup hook, route or default approval.
func NewInstalledPinResolver(ctx context.Context, options PinInstallationOptions) (func(context.Context, *string) (command.PinProfile, error), error) {
	provider, err := importpins.LoadInstalledProvider(ctx, importpins.Installation{
		ArtifactDirectory: options.ArtifactDirectory, ApprovalFile: options.ApprovalFile,
		ReleaseSHA256: options.ReleaseSHA256, ActualBuilds: options.ActualBuilds,
	})
	return pinResolver(provider, err)
}

// PinCatalog is one immutable release seen from two sides: Resolve selects a profile for a new
// Session, and Supports answers whether the release holds exactly a stored profile.
type PinCatalog struct {
	Resolve  func(context.Context, *string) (command.PinProfile, error)
	Supports func(command.PinProfile) bool
}

// NewInstalledPinCatalog prepares local files like NewInstalledPinResolver and keeps the
// Provider's exact-support answer, which the validation admission uses for a stored pin.
func NewInstalledPinCatalog(ctx context.Context, options PinInstallationOptions) (PinCatalog, error) {
	provider, err := importpins.LoadInstalledProvider(ctx, importpins.Installation{
		ArtifactDirectory: options.ArtifactDirectory, ApprovalFile: options.ApprovalFile,
		ReleaseSHA256: options.ReleaseSHA256, ActualBuilds: options.ActualBuilds,
	})
	resolve, err := pinResolver(provider, err)
	if err != nil {
		return PinCatalog{}, err
	}

	return PinCatalog{Resolve: resolve, Supports: provider.SupportsProfile}, nil
}
