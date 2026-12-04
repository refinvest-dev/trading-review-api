package tradingrecord

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewImportArtifactRegistrar belongs to trusted composition. The caller supplies
// the current authorized owner and a verified encrypted Object bound to that Session.
func (m *Module) NewImportArtifactRegistrar(runner *database.Runner) (importartifact.Register, error) {
	if m == nil {
		return nil, importartifact.ErrUnavailable
	}

	return composition.NewImportArtifactRegistrar(m.pool, runner)
}

// LocalArtifactUploadOptions are trusted composition inputs. The root must be
// prepared as private storage and key protection is provided by the caller.
type LocalArtifactUploadOptions = composition.LocalArtifactUploadOptions

// NewLocalImportArtifactUploader connects local storage to Member-fenced registration.
// It installs no public route, wrapping key, supervisor or storage directory.
func (m *Module) NewLocalImportArtifactUploader(runner *database.Runner, options LocalArtifactUploadOptions) (importartifact.UploadCapabilities, error) {
	if m == nil {
		return importartifact.UploadCapabilities{}, importartifact.ErrUnavailable
	}
	return composition.NewLocalImportArtifactUploader(m.pool, runner, options)
}

// PrepareRawUploadRecovery binds recovery for a specific prepared storage root.
// The caller owns scheduling and must join work before closing the capability.
func (m *Module) PrepareRawUploadRecovery(ctx context.Context, runner *database.Runner, root, storageID string) (importartifact.RecoverCandidates, func() error, error) {
	if m == nil {
		return nil, nil, importartifact.ErrUnavailable
	}
	return composition.PrepareRawUploadRecovery(ctx, m.pool, runner, root, storageID)
}
