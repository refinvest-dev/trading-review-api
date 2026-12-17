// Package importing owns ImportSession creation state and its immutable input pins.
package importing

import (
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/timezone"
)

// Session owns its fields. This first slice supports newly created RECEIVED sessions only.
type Session struct {
	id                   ID
	bookID               book.ID
	owner                account.OwnerID
	sourceTimezone       string
	reviewTimezone       string
	declaredPositionMode string
	policy               Policy
	versions             Versions
	status               Status
	deletionGeneration   int64
	deletionPending      bool
	createdAt            time.Time
	updatedAt            time.Time
	version              int64
}

type ID int64

type Status string

const (
	Received         Status = "RECEIVED"
	Validating       Status = "VALIDATING"
	Accepted         Status = "ACCEPTED"
	Rejected         Status = "REJECTED"
	ProcessingFailed Status = "PROCESSING_FAILED"
)

var (
	ErrInvalidInput  = errors.New("invalid new import session")
	ErrInvalidParent = errors.New("invalid or inactive import book parent")
	ErrInvalidState  = errors.New("invalid import session creation state")
)

type NewParams struct {
	ID                   ID
	SourceTimezone       string
	ReviewTimezone       string
	DeclaredPositionMode string
	Policy               Policy
	Versions             Versions
}

// CreationSnapshot is a detached insert value, not a full persisted Session or replay view.
// Artifact/Run/Revision state and restoration of existing sessions are outside this slice.
type CreationSnapshot struct {
	ID                   ID
	BookID               book.ID
	Owner                account.OwnerID
	SourceTimezone       string
	ReviewTimezone       string
	DeclaredPositionMode string
	Policy               Policy
	Versions             Versions
	Status               Status
	DeletionGeneration   int64
	DeletionPending      bool
	CreatedAt            time.Time
	UpdatedAt            time.Time
	Version              int64
}

// New inherits identity from a valid ACTIVE Book and uses explicit ID, pins and time.
// The parent value does not prove current DB/Account guards or caller authority.
func New(parent *book.Book, params NewParams, now time.Time) (*Session, error) {
	parentState, err := parent.Snapshot()
	if err != nil || parentState.Status != account.Active {
		return nil, ErrInvalidParent
	}

	if params.DeclaredPositionMode != parentState.PositionMode {
		return nil, ErrInvalidInput
	}

	at := now.UTC().Round(0)
	s := &Session{
		id:                   params.ID,
		bookID:               parentState.ID,
		owner:                parentState.Owner,
		sourceTimezone:       params.SourceTimezone,
		reviewTimezone:       params.ReviewTimezone,
		declaredPositionMode: params.DeclaredPositionMode,
		policy:               params.Policy,
		versions:             cloneVersions(params.Versions),
		status:               Received,
		createdAt:            at,
		updatedAt:            at,
	}
	if s.validate() != nil {
		return nil, ErrInvalidInput
	}

	return s, nil
}

func (s *Session) ID() ID { return s.id }

// Snapshot validates before exporting a detached creation value.
func (s *Session) Snapshot() (CreationSnapshot, error) {
	if err := s.validate(); err != nil {
		return CreationSnapshot{}, err
	}

	return CreationSnapshot{
		ID:                   s.id,
		BookID:               s.bookID,
		Owner:                s.owner,
		SourceTimezone:       s.sourceTimezone,
		ReviewTimezone:       s.reviewTimezone,
		DeclaredPositionMode: s.declaredPositionMode,
		Policy:               s.policy,
		Versions:             cloneVersions(s.versions),
		Status:               s.status,
		DeletionGeneration:   s.deletionGeneration,
		DeletionPending:      s.deletionPending,
		CreatedAt:            s.createdAt,
		UpdatedAt:            s.updatedAt,
		Version:              s.version,
	}, nil
}

func (s *Session) validate() error {
	if s == nil {
		return ErrInvalidState
	}

	if s.id <= 0 || s.bookID <= 0 || s.owner <= 0 || s.declaredPositionMode != "ONE_WAY" {
		return ErrInvalidState
	}
	if !timezone.Valid(s.sourceTimezone) || !timezone.Valid(s.reviewTimezone) {
		return ErrInvalidState
	}
	if !s.policy.valid() || !s.versions.valid() {
		return ErrInvalidState
	}

	if s.status != Received || s.deletionGeneration != 0 || s.deletionPending || s.version != 0 {
		return ErrInvalidState
	}
	if !validInstant(s.createdAt) || !validInstant(s.updatedAt) || !s.createdAt.Equal(s.updatedAt) {
		return ErrInvalidState
	}

	return nil
}

func validInstant(value time.Time) bool {
	return !value.IsZero() && value.Year() >= 1 && value.Year() <= 9999
}
