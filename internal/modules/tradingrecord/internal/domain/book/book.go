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

type Book struct{ state Snapshot }

func New(parent *account.Account, params NewParams, now time.Time) (*Book, error) {
	scope, err := parent.Snapshot()
	if err != nil || scope.Status != account.Active {
		return nil, ErrInvalidParent
	}
	b := &Book{state: Snapshot{ID: params.ID, AccountID: scope.ID, Owner: scope.Owner, Venue: scope.Venue,
		DisplayName: params.DisplayName, ProductFamily: params.ProductFamily, PositionMode: params.PositionMode,
		SettlementAsset: params.SettlementAsset, ReviewTimezone: params.ReviewTimezone, Status: account.Active,
		CreatedAt: now.UTC().Round(0), UpdatedAt: now.UTC().Round(0)}}
	if now.Before(scope.CreatedAt) || b.validate() != nil {
		return nil, ErrInvalidInput
	}
	return b, nil
}

func Restore(saved Snapshot) (*Book, error) {
	saved = copySnapshot(saved)
	saved.CreatedAt, saved.UpdatedAt = saved.CreatedAt.UTC().Round(0), saved.UpdatedAt.UTC().Round(0)
	b := &Book{state: saved}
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
	s := b.state
	if s.ID <= 0 || s.AccountID <= 0 || s.Owner <= 0 || s.Venue != "BINANCE" || displayname.Validate(s.DisplayName) != nil ||
		s.ProductFamily != "LINEAR_PERPETUAL" || s.PositionMode != "ONE_WAY" || s.SettlementAsset != "USDT" || !validTimezone(s.ReviewTimezone) ||
		s.Version < 0 || account.ValidateLifecycle(s.Status, s.DeletionGeneration) != nil {
		return account.ErrInvalidState
	}
	if s.CreatedAt.IsZero() || s.UpdatedAt.IsZero() || s.CreatedAt.Year() < 1 || s.CreatedAt.Year() > 9999 ||
		s.UpdatedAt.Year() < 1 || s.UpdatedAt.Year() > 9999 || s.UpdatedAt.Before(s.CreatedAt) {
		return account.ErrInvalidState
	}
	if s.LatestLedgerRevisionID != nil && !validLegacyRevision(*s.LatestLedgerRevisionID) {
		return account.ErrInvalidState
	}
	return nil
}

func (b *Book) ID() ID       { return b.state.ID }
func (b *Book) Name() string { return b.state.DisplayName }

func (b *Book) Snapshot() (Snapshot, error) {
	if err := b.validate(); err != nil {
		return Snapshot{}, err
	}
	return copySnapshot(b.state), nil
}

func (b *Book) Rename(name string, now time.Time) (bool, error) {
	if err := b.validate(); err != nil {
		return false, err
	}
	if b.state.Status != account.Active {
		return false, account.ErrNotActive
	}
	if err := displayname.Validate(name); err != nil {
		return false, err
	}
	if now.IsZero() || now.Year() < 1 || now.Year() > 9999 || now.Before(b.state.UpdatedAt) {
		return false, account.ErrInvalidTime
	}
	if name == b.state.DisplayName {
		return false, nil
	}
	candidate := *b
	candidate.state.DisplayName, candidate.state.UpdatedAt = name, now.UTC().Round(0)
	if err := candidate.validate(); err != nil {
		return false, err
	}
	*b = candidate
	return true, nil
}
