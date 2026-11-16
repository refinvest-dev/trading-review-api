package book

import (
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/displayname"
)

var (
	ErrInvalidInput  = errors.New("invalid new book")
	ErrInvalidParent = errors.New("invalid or inactive account parent")
)

type NewParams struct {
	ID                                                                        ID
	DisplayName, ProductFamily, PositionMode, SettlementAsset, ReviewTimezone string
}

// Snapshot is a detached restoration/persistence boundary value; Book owns its own fields.
type Snapshot struct {
	ID                                                                               ID
	AccountID                                                                        account.ID
	Owner                                                                            account.OwnerID
	Venue, DisplayName, ProductFamily, PositionMode, SettlementAsset, ReviewTimezone string
	Status                                                                           account.Status
	DeletionGeneration                                                               int64
	CreatedAt, UpdatedAt                                                             time.Time
	Version                                                                          int64
	// Opaque legacy UUID reference. nil means no published Revision; no new Revision IDs are issued here.
	LatestLedgerRevisionID *string
}

type Book struct {
	id                                                                               ID
	accountID                                                                        account.ID
	owner                                                                            account.OwnerID
	venue, displayName, productFamily, positionMode, settlementAsset, reviewTimezone string
	status                                                                           account.Status
	deletionGeneration                                                               int64
	createdAt, updatedAt                                                             time.Time
	version                                                                          int64
	latestLedgerRevisionID                                                           *string
}

func New(parent *account.Account, params NewParams, now time.Time) (*Book, error) {
	scope, err := parent.Snapshot()
	if err != nil || scope.Status != account.Active {
		return nil, ErrInvalidParent
	}
	at := now.UTC().Round(0)
	b := &Book{id: params.ID, accountID: scope.ID, owner: scope.Owner, venue: scope.Venue,
		displayName: params.DisplayName, productFamily: params.ProductFamily, positionMode: params.PositionMode,
		settlementAsset: params.SettlementAsset, reviewTimezone: params.ReviewTimezone, status: account.Active, createdAt: at, updatedAt: at}
	if now.Before(scope.CreatedAt) || b.validate() != nil {
		return nil, ErrInvalidInput
	}
	return b, nil
}

func Restore(saved Snapshot) (*Book, error) {
	saved = copySnapshot(saved)
	b := &Book{id: saved.ID, accountID: saved.AccountID, owner: saved.Owner, venue: saved.Venue,
		displayName: saved.DisplayName, productFamily: saved.ProductFamily, positionMode: saved.PositionMode,
		settlementAsset: saved.SettlementAsset, reviewTimezone: saved.ReviewTimezone, status: saved.Status,
		deletionGeneration: saved.DeletionGeneration, createdAt: saved.CreatedAt.UTC().Round(0), updatedAt: saved.UpdatedAt.UTC().Round(0),
		version: saved.Version, latestLedgerRevisionID: saved.LatestLedgerRevisionID}
	if err := b.validate(); err != nil {
		return nil, err
	}
	return b, nil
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
	if b == nil {
		return account.ErrInvalidState
	}
	if b.id <= 0 || b.accountID <= 0 || b.owner <= 0 || b.venue != "BINANCE" || displayname.Validate(b.displayName) != nil ||
		b.productFamily != "LINEAR_PERPETUAL" || b.positionMode != "ONE_WAY" || b.settlementAsset != "USDT" || !validTimezone(b.reviewTimezone) ||
		b.version < 0 || account.ValidateLifecycle(b.status, b.deletionGeneration) != nil {
		return account.ErrInvalidState
	}
	if b.createdAt.IsZero() || b.updatedAt.IsZero() || b.createdAt.Year() < 1 || b.createdAt.Year() > 9999 ||
		b.updatedAt.Year() < 1 || b.updatedAt.Year() > 9999 || b.updatedAt.Before(b.createdAt) {
		return account.ErrInvalidState
	}
	if b.latestLedgerRevisionID != nil && !validLegacyRevision(*b.latestLedgerRevisionID) {
		return account.ErrInvalidState
	}
	return nil
}

func (b *Book) ID() ID       { return b.id }
func (b *Book) Name() string { return b.displayName }

func (b *Book) Snapshot() (Snapshot, error) {
	if err := b.validate(); err != nil {
		return Snapshot{}, err
	}
	return copySnapshot(Snapshot{ID: b.id, AccountID: b.accountID, Owner: b.owner, Venue: b.venue, DisplayName: b.displayName,
		ProductFamily: b.productFamily, PositionMode: b.positionMode, SettlementAsset: b.settlementAsset, ReviewTimezone: b.reviewTimezone,
		Status: b.status, DeletionGeneration: b.deletionGeneration, CreatedAt: b.createdAt, UpdatedAt: b.updatedAt, Version: b.version,
		LatestLedgerRevisionID: b.latestLedgerRevisionID}), nil
}

func (b *Book) Rename(name string, now time.Time) (bool, error) {
	if err := b.validate(); err != nil {
		return false, err
	}
	if b.status != account.Active {
		return false, account.ErrNotActive
	}
	if err := displayname.Validate(name); err != nil {
		return false, err
	}
	if now.IsZero() || now.Year() < 1 || now.Year() > 9999 || now.Before(b.updatedAt) {
		return false, account.ErrInvalidTime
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
