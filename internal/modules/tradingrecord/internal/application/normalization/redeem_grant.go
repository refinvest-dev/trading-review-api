package normalization

import (
	"context"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
)

type Redeemer struct {
	grants  persistence.ArtifactGrantConsumer
	objects storage.RawObjectReader
	tokens  GrantTokens
	now     func() time.Time
}

func NewRedeemer(grants persistence.ArtifactGrantConsumer, objects storage.RawObjectReader, tokens GrantTokens,
	now func() time.Time,
) (*Redeemer, error) {
	if grants == nil || objects == nil || tokens == nil || now == nil {
		return nil, artifactgrant.ErrInvalidArgument
	}
	return &Redeemer{grants: grants, objects: objects, tokens: tokens, now: now}, nil
}

// Execute commits the single use before it reads. A later failure never makes the grant usable again.
func (r *Redeemer) Execute(ctx context.Context, token string) (artifactgrant.Download, error) {
	var none artifactgrant.Download
	hash, ok := r.tokens.VerifiedHash(token)
	if !ok {
		return none, artifactgrant.ErrNotFound
	}
	grant, found, err := r.grants.ConsumeGrant(ctx, hash, r.now())
	if err != nil {
		return none, unavailable(ctx)
	}
	if !found {
		return none, artifactgrant.ErrNotFound
	}

	body, err := r.objects.Read(ctx, storage.RawReadRequest{
		ArtifactID: grant.ArtifactID, ObjectKey: grant.ObjectKey, KeyVersion: grant.KeyVersion,
		WrappedDEK: grant.WrappedDEK, SHA256: grant.SHA256, ByteSize: grant.ByteSize,
	})
	if err != nil {
		return none, unavailable(ctx)
	}
	return artifactgrant.Download{Body: body, ByteSize: grant.ByteSize, ContentType: grant.ContentType}, nil
}
