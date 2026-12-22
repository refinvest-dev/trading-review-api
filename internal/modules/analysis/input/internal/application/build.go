// Package application writes the two input files of an analysis from a published Revision and
// verifies the Revision's own hashes and counts while it writes them.
package application

import (
	"context"
	"errors"
	"io"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/analyticsinput"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/input/internal/domain"
	shared "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	revision "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analyticsrevision"
)

// Builder holds no transaction: every read it makes is complete before it writes the next bytes.
type Builder struct {
	revisions revision.Reader
	pageSize  int
}

func NewBuilder(revisions revision.Reader, pageSize int) *Builder {
	return &Builder{revisions: revisions, pageSize: pageSize}
}

func (b *Builder) Build(ctx context.Context, command contract.Command, ledger, manifest io.Writer) (
	contract.Result, error,
) {
	config, err := shared.ParseConfig(command.AnalysisConfigJSON)
	if err != nil {
		return contract.Result{}, errors.Join(contract.ErrInvalidArgument, err)
	}
	versions, err := shared.ParseVersionSet(command.TargetVersionSetJSON)
	if err != nil {
		return contract.Result{}, errors.Join(contract.ErrInvalidArgument, err)
	}
	if !domain.ValidReference(command.LedgerReferenceID) || !domain.ValidReference(command.ManifestReferenceID) ||
		ledger == nil || manifest == nil {
		return contract.Result{}, contract.ErrInvalidArgument
	}

	request := revision.Request{OwnerID: command.OwnerID, RevisionID: command.RevisionID}
	header, err := b.revisions.Revision(ctx, request)
	if err != nil {
		return contract.Result{}, failure(err)
	}
	published, err := readManifest(header)
	if err != nil {
		return contract.Result{}, err
	}

	manifestFile := newFile(manifest)
	manifestFile.write(published.canonical)
	if manifestFile.err != nil {
		return contract.Result{}, failure(manifestFile.err)
	}

	ledgerFile := newFile(ledger)
	if err := b.writeLedger(ctx, ledgerFile, request, header, published); err != nil {
		return contract.Result{}, err
	}

	// The Revision cannot change, but its owner can have asked to delete it while the pages were read.
	if _, err := b.revisions.Revision(ctx, request); err != nil {
		return contract.Result{}, failure(err)
	}

	ledgerContent := ledgerFile.content(command.LedgerReferenceID)
	manifestContent := manifestFile.content(command.ManifestReferenceID)
	identity, err := domain.NewIdentity(domain.IdentityParams{
		LedgerRevisionID:       header.ID,
		LedgerRevisionContent:  ledgerContent,
		ReconciliationManifest: manifestContent,
		ManifestHash:           header.ManifestHash,
		LedgerContentHash:      header.LedgerContentHash,
		Config:                 config,
		TargetVersionSet:       versions,
		Capabilities:           header.Capabilities,
	})
	if err != nil {
		return contract.Result{}, errors.Join(contract.ErrIntegrity, err)
	}

	return contract.Result{
		AnalysisConfigJSON:     config.CanonicalJSON(),
		AnalysisConfigHash:     config.Hash(),
		InputIdentityJSON:      identity.CanonicalJSON(),
		AnalysisInputHash:      identity.Hash(),
		LedgerContentHash:      header.LedgerContentHash,
		ManifestHash:           header.ManifestHash,
		CapabilitySnapshot:     identity.Capabilities(),
		LedgerRevisionContent:  artifact(ledgerContent, domain.LedgerMediaType),
		ReconciliationManifest: artifact(manifestContent, domain.ManifestMediaType),
	}, nil
}

func artifact(content domain.ArtifactContent, mediaType string) contract.Artifact {
	return contract.Artifact{
		CoreReferenceID: content.CoreReferenceID, MediaType: mediaType,
		ByteSize: content.ByteSize, SHA256: content.SHA256,
	}
}

// failure maps a read or write error to the contract, keeping a cancelled context visible.
func failure(err error) error {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, revision.ErrInvalidArgument):
		return contract.ErrInvalidArgument
	case errors.Is(err, revision.ErrNotFound):
		return contract.ErrNotFound
	case errors.Is(err, revision.ErrUnsupported):
		return contract.ErrUnsupported
	case errors.Is(err, revision.ErrIntegrity):
		return contract.ErrIntegrity
	default:
		return errors.Join(contract.ErrUnavailable, err)
	}
}
