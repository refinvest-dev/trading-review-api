package account

import (
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/displayname"
)

// Account owns its fields and changes them only through validated domain operations.
type Account struct {
	id                 ID
	owner              OwnerID
	venue              string
	displayName        string
	status             Status
	deletionGeneration int64
	createdAt          time.Time
	updatedAt          time.Time
	version            int64
}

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

// Snapshot is a detached value for restoration/persistence mapping, not internal state, a DB row or an HTTP response.
type Snapshot struct {
	ID                   ID
	Owner                OwnerID
	Venue, DisplayName   string
	Status               Status
	DeletionGeneration   int64
	CreatedAt, UpdatedAt time.Time
	Version              int64
}

// New uses an explicitly supplied identity and instant; it never generates either.
func New(params NewParams, now time.Time) (*Account, error) {
	at := now.UTC().Round(0)
	a := &Account{
		id:          params.ID,
		owner:       params.Owner,
		venue:       params.Venue,
		displayName: params.DisplayName,
		status:      Active,
		createdAt:   at,
		updatedAt:   at,
	}
	if a.validate() != nil {
		return nil, ErrInvalidInput
	}

	return a, nil
}

// Restore preserves saved identity/state/version and performs no creation side effects.
func Restore(saved Snapshot) (*Account, error) {
	a := &Account{
		id:                 saved.ID,
		owner:              saved.Owner,
		venue:              saved.Venue,
		displayName:        saved.DisplayName,
		status:             saved.Status,
		deletionGeneration: saved.DeletionGeneration,
		createdAt:          saved.CreatedAt.UTC().Round(0),
		updatedAt:          saved.UpdatedAt.UTC().Round(0),
		version:            saved.Version,
	}
	if err := a.validate(); err != nil {
		return nil, err
	}

	return a, nil
}

func (a *Account) ID() ID { return a.id }

func (a *Account) Name() string { return a.displayName }

func (a *Account) Snapshot() (Snapshot, error) {
	if err := a.validate(); err != nil {
		return Snapshot{}, err
	}

	return Snapshot{
		ID:                 a.id,
		Owner:              a.owner,
		Venue:              a.venue,
		DisplayName:        a.displayName,
		Status:             a.status,
		DeletionGeneration: a.deletionGeneration,
		CreatedAt:          a.createdAt,
		UpdatedAt:          a.updatedAt,
		Version:            a.version,
	}, nil
}

// Rename changes only business metadata. Persistence advances the expected version.
func (a *Account) Rename(name string, now time.Time) (bool, error) {
	if err := a.validate(); err != nil {
		return false, err
	}

	if a.status != Active {
		return false, ErrNotActive
	}

	if err := displayname.Validate(name); err != nil {
		return false, err
	}

	if !validInstant(now) || now.Before(a.updatedAt) {
		return false, ErrInvalidTime
	}
	if name == a.displayName {
		return false, nil
	}

	candidate := *a
	candidate.displayName, candidate.updatedAt = name, now.UTC().Round(0)
	if err := candidate.validate(); err != nil {
		return false, err
	}

	*a = candidate
	return true, nil
}

func (a *Account) validate() error {
	if a == nil {
		return ErrInvalidState
	}
	if a.id <= 0 || a.owner <= 0 || a.venue != "BINANCE" || displayname.Validate(a.displayName) != nil ||
		a.version < 0 || ValidateLifecycle(a.status, a.deletionGeneration) != nil {
		return ErrInvalidState
	}
	if !validInstant(a.createdAt) || !validInstant(a.updatedAt) || a.updatedAt.Before(a.createdAt) {
		return ErrInvalidState
	}

	return nil
}

func validInstant(value time.Time) bool {
	return !value.IsZero() && value.Year() >= 1 && value.Year() <= 9999
}
