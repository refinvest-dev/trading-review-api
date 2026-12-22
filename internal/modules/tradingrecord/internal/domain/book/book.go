package book

import (
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/displayname"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

type Book struct {
	id                     ident.BookID
	accountID              ident.AccountID
	owner                  ident.OwnerID
	venue                  string
	displayName            string
	productFamily          string
	positionMode           string
	settlementAsset        string
	reviewTimezone         string
	status                 lifecycle.Status
	deletionGeneration     int64
	createdAt              time.Time
	updatedAt              time.Time
	version                int64
	latestLedgerRevisionID *string
}

var (
	ErrInvalidInput  = errors.New("invalid new book")
	ErrInvalidParent = errors.New("invalid or inactive account parent")
)

type NewParams struct {
	ID              ident.BookID
	DisplayName     string
	ProductFamily   string
	PositionMode    string
	SettlementAsset string
	ReviewTimezone  string
}

// Snapshot is a detached restoration/persistence boundary value; Book owns its own fields.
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

func New(parent *account.Account, params NewParams, now time.Time) (*Book, error) {
	scope, err := parent.Snapshot()
	if err != nil || scope.Status != lifecycle.Active {
		return nil, ErrInvalidParent
	}

	at := now.UTC().Round(0)
	b := &Book{
		id:              params.ID,
		accountID:       scope.ID,
		owner:           scope.Owner,
		venue:           scope.Venue,
		displayName:     params.DisplayName,
		productFamily:   params.ProductFamily,
		positionMode:    params.PositionMode,
		settlementAsset: params.SettlementAsset,
		reviewTimezone:  params.ReviewTimezone,
		status:          lifecycle.Active,
		createdAt:       at,
		updatedAt:       at,
	}
	if b.validate() != nil {
		return nil, ErrInvalidInput
	}

	return b, nil
}

func Restore(saved Snapshot) (*Book, error) {
	saved = copySnapshot(saved)
	b := &Book{
		id:                     saved.ID,
		accountID:              saved.AccountID,
		owner:                  saved.Owner,
		venue:                  saved.Venue,
		displayName:            saved.DisplayName,
		productFamily:          saved.ProductFamily,
		positionMode:           saved.PositionMode,
		settlementAsset:        saved.SettlementAsset,
		reviewTimezone:         saved.ReviewTimezone,
		status:                 saved.Status,
		deletionGeneration:     saved.DeletionGeneration,
		createdAt:              saved.CreatedAt.UTC().Round(0),
		updatedAt:              saved.UpdatedAt.UTC().Round(0),
		version:                saved.Version,
		latestLedgerRevisionID: saved.LatestLedgerRevisionID,
	}
	if err := b.validate(); err != nil {
		return nil, err
	}

	return b, nil
}

func (b *Book) ID() ident.BookID { return b.id }

func (b *Book) Name() string { return b.displayName }

func (b *Book) Snapshot() (Snapshot, error) {
	if err := b.validate(); err != nil {
		return Snapshot{}, err
	}

	return copySnapshot(b.snapshot()), nil
}

func (b *Book) Rename(name string, now time.Time) (bool, error) {
	if err := b.validate(); err != nil {
		return false, err
	}

	if b.status != lifecycle.Active {
		return false, lifecycle.ErrNotActive
	}

	if err := displayname.Validate(name); err != nil {
		return false, err
	}

	if now.IsZero() || now.Year() < 1 || now.Year() > 9999 || now.Before(b.updatedAt) {
		return false, lifecycle.ErrInvalidTime
	}
	if name == b.displayName {
		return false, nil
	}

	candidate := *b
	candidate.displayName, candidate.updatedAt = name, now.UTC().Round(0)
	if err := candidate.validate(); err != nil {
		return false, err
	}

	*b = candidate
	return true, nil
}

func (b *Book) snapshot() Snapshot {
	return Snapshot{
		ID:                     b.id,
		AccountID:              b.accountID,
		Owner:                  b.owner,
		Venue:                  b.venue,
		DisplayName:            b.displayName,
		ProductFamily:          b.productFamily,
		PositionMode:           b.positionMode,
		SettlementAsset:        b.settlementAsset,
		ReviewTimezone:         b.reviewTimezone,
		Status:                 b.status,
		DeletionGeneration:     b.deletionGeneration,
		CreatedAt:              b.createdAt,
		UpdatedAt:              b.updatedAt,
		Version:                b.version,
		LatestLedgerRevisionID: b.latestLedgerRevisionID,
	}
}

func copySnapshot(saved Snapshot) Snapshot {
	if saved.LatestLedgerRevisionID != nil {
		value := *saved.LatestLedgerRevisionID
		saved.LatestLedgerRevisionID = &value
	}

	return saved
}

func validLegacyRevision(value string) bool {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return false
	}

	_, err := hex.DecodeString(strings.ReplaceAll(value, "-", ""))
	return err == nil
}

func (b *Book) validate() error {
	if b == nil || !ValidReviewTimezone(b.reviewTimezone) {
		return lifecycle.ErrInvalidState
	}

	return b.snapshot().ValidatePersistedMetadata()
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
