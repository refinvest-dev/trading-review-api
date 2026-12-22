package importpins

import (
	"context"
	"io"
	"path/filepath"
	"strings"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
)

// Installation uses protected local paths and separately measured actual builds.
// File bytes cannot establish their own approval authority or deployment identity.
type Installation struct {
	ArtifactDirectory string
	ApprovalFile      string
	ReleaseSHA256     string
	ActualBuilds      command.PinBuildBindings
}

func LoadInstalledProvider(ctx context.Context, options Installation) (*Provider, error) {
	return loadInstalledProvider(ctx, options, openInstallationDirectory)
}

func loadInstalledProvider(ctx context.Context, options Installation,
	open func(context.Context, string) (installationDirectory, error),
) (provider *Provider, err error) {
	if ctx == nil {
		return nil, ErrSupplyTrust
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, bounded := ctx.Deadline(); !bounded {
		return nil, ErrSupplyTrust
	}
	defer func() {
		if cause := ctx.Err(); cause != nil {
			provider, err = nil, cause
		}
	}()
	if !outsideArtifactRoot(options.ArtifactDirectory, options.ApprovalFile) || !supplyDigest(options.ReleaseSHA256) {
		return nil, ErrSupplyTrust
	}
	for _, build := range []string{options.ActualBuilds.ProducerSHA256, options.ActualBuilds.ReaderSHA256, options.ActualBuilds.ComputeSHA256} {
		if !supplyDigest(build) {
			return nil, ErrSupplyTrust
		}
	}

	approvalDir, err := open(ctx, filepath.Dir(options.ApprovalFile))
	if err != nil {
		return nil, installationError(ctx)
	}
	defer func() {
		if closeErr := approvalDir.Close(); closeErr != nil && err == nil {
			provider, err = nil, ErrSupplyIO
		}
	}()
	reader, err := approvalDir.OpenRegular(ctx, filepath.Base(options.ApprovalFile))
	if err != nil {
		return nil, installationError(ctx)
	}
	rawApproval, err := readInstallation(ctx, reader, maxApprovalBytes)
	if err != nil {
		return nil, err
	}
	schemas, err := compileSupplySchemas()
	if err != nil {
		return nil, err
	}
	approval, err := decodeApproval(ctx, rawApproval, schemas, options.ReleaseSHA256, options.ActualBuilds)
	if err != nil {
		return nil, err
	}

	artifacts, err := open(ctx, options.ArtifactDirectory)
	if err != nil {
		return nil, installationError(ctx)
	}
	defer func() {
		if closeErr := artifacts.Close(); closeErr != nil && err == nil {
			provider, err = nil, ErrSupplyIO
		}
	}()
	names, err := artifacts.Names(maxSupplyArtifacts + 1)
	if err != nil && err != io.EOF {
		return nil, ErrSupplyIO
	}
	if len(names) == 0 || len(names) > maxSupplyArtifacts {
		return nil, pinport.ErrBudget
	}
	inventory := make([]string, 0, len(names))
	for _, name := range names {
		if !strings.HasSuffix(name, ".json") || !supplyDigest(strings.TrimSuffix(name, ".json")) {
			return nil, pinport.ErrBinding
		}
		inventory = append(inventory, strings.TrimSuffix(name, ".json"))
	}
	provider, err = LoadProvider(ctx, inventory, func(ctx context.Context, digest string) (io.ReadCloser, error) {
		return artifacts.OpenRegular(ctx, digest+".json")
	}, SupplyTrust{ReleaseSHA256: options.ReleaseSHA256, Builds: options.ActualBuilds, VerifySupport: approval.verify})
	if err != nil {
		return nil, err
	}
	if err := approval.finish(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return provider, nil
}

func installationError(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return ErrSupplyIO
}
