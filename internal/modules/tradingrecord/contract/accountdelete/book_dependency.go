package accountdelete

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

type BookDependencyVerification struct {
	Resolve func(context.Context, Lease, int64) (bookdelete.CompletedBook, error)
	Record  func(context.Context, Lease, bookdelete.CompletedBook) (BookDependencyProof, error)
}

type BookDependencyProof struct {
	BookID        int64
	BookRequestID int64
	VerifiedAt    time.Time
}

var ErrBookProofUnconfirmed = errors.New("independent Book deletion proof is unconfirmed")
