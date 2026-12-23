// Package bookstate owns the stored state of a Book that Record writers read under a row lock.
// Creating and changing a Book stays with the Book Aggregate.
package bookstate

import (
	"encoding/hex"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/displayname"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

// Snapshot is a detached restoration/persistence boundary value; the Book Aggregate owns its own fields.
type Snapshot struct {
	ID                   ident.BookID
	AccountID            ident.AccountID
	Owner                ident.OwnerID
	Venue                string
	DisplayName          string
	ProductFamily        string
	PositionMode         string
	SettlementAsset      string
	ReviewTimezone       string
	Status               lifecycle.Status
	DeletionGeneration   int64
	CreatedAt, UpdatedAt time.Time
	Version              int64
	// Opaque legacy UUID reference. nil means no published Revision; no new Revision IDs are issued here.
	LatestLedgerRevisionID *string
}

// ValidatePersistedMetadata validates a locked replay record without restoring an Aggregate.
// The caller must separately match the original request and verify access before returning it.
func (s Snapshot) ValidatePersistedMetadata() error {
	if s.ID <= 0 ||
		s.AccountID <= 0 ||
		s.Owner <= 0 ||
		s.Venue != "BINANCE" ||
		displayname.Validate(s.DisplayName) != nil ||
		s.ProductFamily != "LINEAR_PERPETUAL" ||
		s.PositionMode != "ONE_WAY" ||
		s.SettlementAsset != "USDT" ||
		!ValidReviewTimezoneText(s.ReviewTimezone) ||
		s.Version < 0 ||
		lifecycle.Validate(s.Status, s.DeletionGeneration) != nil {
		return lifecycle.ErrInvalidState
	}
	if s.CreatedAt.IsZero() ||
		s.UpdatedAt.IsZero() ||
		s.CreatedAt.UTC().Year() < 1 ||
		s.CreatedAt.UTC().Year() > 9999 ||
		s.UpdatedAt.UTC().Year() < 1 ||
		s.UpdatedAt.UTC().Year() > 9999 ||
		s.UpdatedAt.Before(s.CreatedAt) {
		return lifecycle.ErrInvalidState
	}
	if s.LatestLedgerRevisionID != nil && !validLegacyRevision(*s.LatestLedgerRevisionID) {
		return lifecycle.ErrInvalidState
	}

	return nil
}

// ValidReviewTimezoneText checks shape without choosing which names may be used for new Books.
func ValidReviewTimezoneText(name string) bool {
	return utf8.ValidString(name) && strings.IndexByte(name, 0) < 0 && strings.TrimSpace(name) != ""
}

func validLegacyRevision(value string) bool {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return false
	}

	_, err := hex.DecodeString(strings.ReplaceAll(value, "-", ""))
	return err == nil
}
