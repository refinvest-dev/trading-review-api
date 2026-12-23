// Package accountstate owns the stored state of an Account that Record writers read under a row lock and
// the rule that decides whether its owner may still see it. Creating and changing an Account stays with
// the Account Aggregate.
package accountstate

import (
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/displayname"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

// Snapshot is a detached value for restoration/persistence mapping, not internal state, a DB row or an HTTP response.
type Snapshot struct {
	ID                   ident.AccountID
	Owner                ident.OwnerID
	Venue, DisplayName   string
	Status               lifecycle.Status
	DeletionGeneration   int64
	CreatedAt, UpdatedAt time.Time
	Version              int64
}

// ValidatePersistedMetadata validates a locked Account without restoring an Aggregate.
// The caller must separately check the owner, status and tombstone that its operation requires.
func (s Snapshot) ValidatePersistedMetadata() error {
	if s.ID <= 0 || s.Owner <= 0 || s.Venue != "BINANCE" || displayname.Validate(s.DisplayName) != nil ||
		s.Version < 0 || lifecycle.Validate(s.Status, s.DeletionGeneration) != nil {
		return lifecycle.ErrInvalidState
	}
	if !validInstant(s.CreatedAt) || !validInstant(s.UpdatedAt) || s.UpdatedAt.Before(s.CreatedAt) {
		return lifecycle.ErrInvalidState
	}

	return nil
}

func validInstant(value time.Time) bool {
	year := value.UTC().Year()
	return !value.IsZero() && year >= 1 && year <= 9999
}
