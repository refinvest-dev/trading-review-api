package account

import (
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/displayname"
)

var (
	ErrInvalidInput = errors.New("invalid new account")
	ErrNotActive    = errors.New("account or book is not active")
	ErrInvalidTime  = errors.New("invalid metadata time")
)

type NewParams struct {
	ID                 ID
	Owner              OwnerID
	Venue, DisplayName string
}

// Snapshot is a domain value for persistence mapping, not a database row or HTTP response.
type Snapshot struct {
	ID                   ID
	Owner                OwnerID
	Venue, DisplayName   string
	Status               Status
	DeletionGeneration   int64
	CreatedAt, UpdatedAt time.Time
	Version              int64
}

type Account struct{ state Snapshot }

// New uses an explicitly supplied identity and instant; it never generates either.
func New(params NewParams, now time.Time) (*Account, error) {
	a := &Account{state: Snapshot{ID: params.ID, Owner: params.Owner, Venue: params.Venue, DisplayName: params.DisplayName,
		Status: Active, CreatedAt: now.UTC().Round(0), UpdatedAt: now.UTC().Round(0)}}
	if a.validate() != nil {
		return nil, ErrInvalidInput
	}
	return a, nil
}

// Restore preserves saved identity/state/version and performs no creation side effects.
func Restore(saved Snapshot) (*Account, error) {
	saved.CreatedAt, saved.UpdatedAt = saved.CreatedAt.UTC().Round(0), saved.UpdatedAt.UTC().Round(0)
	a := &Account{state: saved}
	if err := a.validate(); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *Account) validate() error {
	if a == nil {
		return ErrInvalidState
	}
	s := a.state
	if s.ID <= 0 || s.Owner <= 0 || s.Venue != "BINANCE" || displayname.Validate(s.DisplayName) != nil ||
		s.Version < 0 || ValidateLifecycle(s.Status, s.DeletionGeneration) != nil {
		return ErrInvalidState
	}
	if !validInstant(s.CreatedAt) || !validInstant(s.UpdatedAt) || s.UpdatedAt.Before(s.CreatedAt) {
		return ErrInvalidState
	}
	return nil
}

func validInstant(value time.Time) bool {
	return !value.IsZero() && value.Year() >= 1 && value.Year() <= 9999
}

func (a *Account) ID() ID       { return a.state.ID }
func (a *Account) Name() string { return a.state.DisplayName }

func (a *Account) Snapshot() (Snapshot, error) {
	if err := a.validate(); err != nil {
		return Snapshot{}, err
	}
	return a.state, nil
}

// Rename changes only business metadata. Persistence advances the expected version.
func (a *Account) Rename(name string, now time.Time) (bool, error) {
	if err := a.validate(); err != nil {
		return false, err
	}
	if a.state.Status != Active {
		return false, ErrNotActive
	}
	if err := displayname.Validate(name); err != nil {
		return false, err
	}
	if !validInstant(now) || now.Before(a.state.UpdatedAt) {
		return false, ErrInvalidTime
	}
	if name == a.state.DisplayName {
		return false, nil
	}
	candidate := *a
	candidate.state.DisplayName, candidate.state.UpdatedAt = name, now.UTC().Round(0)
	if err := candidate.validate(); err != nil {
		return false, err
	}
	*a = candidate
	return true, nil
}
