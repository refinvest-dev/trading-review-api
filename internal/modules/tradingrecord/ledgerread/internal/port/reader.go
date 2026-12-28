// Package port declares what the LedgerRevision reads need from storage.
package port

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ledgerrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ledgerread/internal/domain"
)

// Stored is one published Revision as it was saved. Revision lacks the values that the Domain derives from
// the other fields: Coverage, CoverageCompleteness and Instruments.
type Stored struct {
	Revision          ledgerrevision.Revision
	Observations      []domain.Observation
	UnitStatuses      []string
	RecordInstruments []string
	Terms             []domain.Term
}

// Reader checks the owner, the parents and the Session deletion in the statement that reads the rows. It
// returns ErrNotFound, ErrDeleted, ErrIntegrity or ErrUnavailable of the contract, or the database failure.
type Reader interface {
	GetByID(ctx context.Context, owner ident.OwnerID, revisionID string) (Stored, error)
	// ListByBookID returns the page in descending revision number and the count of all visible Revisions.
	ListByBookID(ctx context.Context, owner ident.OwnerID, book ident.BookID, offset int64, size int32) ([]Stored, int64, error)
}
