package port

import (
	"context"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/domain"
)

// Publication is a verified stage of the claimed dispatch.
type Publication struct {
	Claim     ClaimedResult
	Header    StageHeader
	Verified  domain.VerifiedResult
	Artifacts []normalizationrun.ArtifactInput
}

// PublicationStore publishes a verified stage inside one transaction. PublicationOpen is its first statement,
// then the publication scope, then the lease.
type PublicationStore interface {
	// PublicationOpen holds the transition fence until the transaction ends and reports whether it is open.
	PublicationOpen(context.Context) (bool, error)
	// LockPublicationScope locks the Book for change, so revision numbers of one Book are assigned one at a time.
	LockPublicationScope(context.Context, ClaimedDispatch) (bool, error)
	// LockRaw locks the pinned raw files and reports whether every one can still be re-read.
	LockRaw(context.Context, ClaimedDispatch, []normalizationrun.ArtifactInput, time.Time) (bool, error)
	// HoldPublication keeps the verified stage and releases the claim until next.
	HoldPublication(ctx context.Context, claim ClaimedDispatch, code string, next, now time.Time) (bool, error)
	// Publish writes the Revision, its members, the accepted Session, the Book pointer and the acknowledgement.
	Publish(context.Context, Publication, time.Time) error
	// StaleGeneration returns the deletion generation now in force for the claim's scope, or 0 without one.
	StaleGeneration(context.Context, ClaimedDispatch) (int64, error)
	// DiscardStale closes the claim as obsolete and tells Compute that its payload was discarded.
	DiscardStale(ctx context.Context, claim ClaimedResult, header StageHeader, generation int64, now time.Time) (bool, error)
}
