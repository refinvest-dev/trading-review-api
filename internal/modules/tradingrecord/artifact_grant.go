package tradingrecord

import (
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// ArtifactGrantOptions configure single-read access to raw artifacts for a Normalization dispatch.
type ArtifactGrantOptions = composition.ArtifactGrantOptions

// ArtifactGrants is the issuing capability and the handler for artifactgrant.RedemptionPath.
type ArtifactGrants struct {
	Issue      artifactgrant.Issue
	Redemption http.Handler
	Close      func() error
}

// NewArtifactGrants prepares the capability for trusted composition. It installs no route and no Worker.
func (m *Module) NewArtifactGrants(runner *database.Runner, options ArtifactGrantOptions) (ArtifactGrants, error) {
	if m == nil {
		return ArtifactGrants{}, artifactgrant.ErrUnavailable
	}
	issue, redemption, close, err := composition.NewArtifactGrants(m.pool, runner, options)
	if err != nil {
		return ArtifactGrants{}, err
	}
	return ArtifactGrants{Issue: issue, Redemption: redemption, Close: close}, nil
}
