package tradingrecord

import (
	"context"
	"io"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// ImportPinProfile preserves the root name for the shared public composition value.
// It is not an HTTP DTO; approval remains a trusted dependency's responsibility.
type ImportPinProfile = command.PinProfile

// ImportPinOrigin preserves the root's public composition name.
type ImportPinOrigin = command.PinOrigin

type ImportCreationOptions struct {
	NextID             func(context.Context) (int64, error)
	ReplayProbeTimeout time.Duration
	Now                func() time.Time
	AuthorizeOwner     func(context.Context, string) error
	ResolvePins        func(context.Context, *string) (ImportPinProfile, error)
}

// NewImportCreator installs no route/schema/default approval.
func (m *Module) NewImportCreator(runner *database.Runner, options ImportCreationOptions) (func(context.Context, command.Command) (command.Result, error), error) {
	if m == nil {
		return nil, command.ErrUnavailable
	}

	return composition.NewImportCreator(
		m.pool, runner, options.NextID, options.Now, options.AuthorizeOwner, options.ResolvePins, options.ReplayProbeTimeout,
	)
}

type ImportAdmissionOptions struct {
	NextID             func(context.Context) (int64, error)
	ReplayProbeTimeout time.Duration
	Now                func() time.Time
	ResolvePins        func(context.Context, *string) (ImportPinProfile, error)
}

// NewImportAdmission prepares ADR-091 admission and its post-commit response read.
// The caller must supply the verified Import creation Member and policy revision.
func (m *Module) NewImportAdmission(runner *database.Runner, options ImportAdmissionOptions) (command.Admit, error) {
	if m == nil {
		return nil, command.ErrUnavailable
	}
	return composition.NewImportAdmission(m.pool, runner, options.NextID, options.Now, options.ResolvePins, options.ReplayProbeTimeout)
}

// ImportPinBuildBindings and ImportPinSupportBinding are trusted composition data.
// They do not assert approval or expose internal Domain/Adapter types.
type ImportPinBuildBindings = command.PinBuildBindings
type ImportPinSupportBinding = command.PinSupportBinding

// ImportPinSupplyOptions is supplied by protected deployment composition.
// OpenArtifact must honor ctx during Open/Read and release its resource on Close.
// VerifySupport must check an independently verified report for the exact tuple.
type ImportPinSupplyOptions struct {
	ReleaseSHA256 string
	Inventory     []string
	OpenArtifact  func(context.Context, string) (io.ReadCloser, error)
	ActualBuilds  ImportPinBuildBindings
	VerifySupport func(context.Context, ImportPinSupportBinding) error
}

// NewImportPinResolver prepares one immutable release under a finite ctx deadline.
// It installs no runtime route, file path, environment setting or default trust.
func NewImportPinResolver(ctx context.Context, options ImportPinSupplyOptions) (func(context.Context, *string) (ImportPinProfile, error), error) {
	return composition.NewImportPinResolver(ctx, options.ReleaseSHA256, options.Inventory,
		options.OpenArtifact, options.ActualBuilds, options.VerifySupport)
}

// ImportPinInstallationOptions locates protected deployment files. ActualBuilds
// must come from independent deployment measurement, not from those files.
type ImportPinInstallationOptions struct {
	ArtifactDirectory string
	ApprovalFile      string
	ReleaseSHA256     string
	ActualBuilds      ImportPinBuildBindings
}

// NewInstalledImportPinResolver reads and closes one immutable local supply.
// It installs no environment setting, startup hook, route or default approval.
func NewInstalledImportPinResolver(ctx context.Context, options ImportPinInstallationOptions) (func(context.Context, *string) (ImportPinProfile, error), error) {
	return composition.NewInstalledImportPinResolver(ctx, options.ArtifactDirectory, options.ApprovalFile,
		options.ReleaseSHA256, options.ActualBuilds)
}

// ImportPinCatalog pairs the resolver with the exact-support check over the same loaded release.
type ImportPinCatalog = composition.ImportPinCatalog

// NewInstalledImportPinCatalog reads and closes one immutable local supply, like NewInstalledImportPinResolver.
func NewInstalledImportPinCatalog(ctx context.Context, options ImportPinInstallationOptions) (ImportPinCatalog, error) {
	return composition.NewInstalledImportPinCatalog(ctx, options.ArtifactDirectory, options.ApprovalFile,
		options.ReleaseSHA256, options.ActualBuilds)
}
