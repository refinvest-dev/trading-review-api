package persistence

import (
	"context"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analyticsrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
)

// AnalyticsRevisionHeader is the stored header with the result pair it was published under.
type AnalyticsRevisionHeader struct {
	ResultSchemaVersion            string
	ResultHashSpecificationVersion string
	Revision                       query.Revision
}

// AnalyticsRevisionReader reads a Revision the owner can currently see. Every method answers
// query.ErrNotFound once the owner can no longer see it.
type AnalyticsRevisionReader interface {
	Revision(ctx context.Context, owner account.OwnerID, revisionID string) (AnalyticsRevisionHeader, error)
	Records(ctx context.Context, owner account.OwnerID, revisionID, after string, size int) ([]query.Record, error)
	SourceReferences(ctx context.Context, owner account.OwnerID, revisionID, after string,
		size int) ([]query.SourceReference, error)
	EngineInputs(ctx context.Context, owner account.OwnerID, revisionID, after string,
		size int) ([]query.EngineInput, error)
}

// AnalyticsRevisionTx runs one read in its own transaction.
type AnalyticsRevisionTx func(context.Context, func(context.Context, AnalyticsRevisionReader) error) error
