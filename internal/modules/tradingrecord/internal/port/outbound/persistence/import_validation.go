package persistence

import (
	"context"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/importpins"
)

// ImportValidationStore is one transaction's validation admission. The caller has already taken the
// transition gate and the Member lock; the methods follow the lock order Account → Book → Session → Artifact.
type ImportValidationStore interface {
	ValidationBook(context.Context, account.OwnerID, importing.ID) (book.ID, error)
	LockValidationScope(context.Context, account.OwnerID, book.ID, importing.ID) (ValidationScope, error)
	ClaimValidationKey(context.Context, account.OwnerID, string, string) (ValidationClaim, error)
	ActiveRunIsCurrent(context.Context, ValidationScope) (bool, error)
	LoadValidationPins(context.Context, ValidationScope) (ValidationPins, error)
	LockValidationArtifacts(context.Context, ValidationScope) ([]ValidationArtifact, error)
	InsertAdmission(context.Context, ValidationScope, normalization.Admission) error
	CompleteValidationKey(context.Context, account.OwnerID, string, importing.ID) error
	ValidationView(context.Context, ValidationScope, time.Time) (importsession.SessionView, error)
}

// ValidationScope is the locked Session with the Book facts the admission is checked against.
type ValidationScope struct {
	Owner               account.OwnerID
	ID                  importing.ID
	BookID              book.ID
	Status              importing.Status
	Generation, Version int64
	UpdatedAt           time.Time
	// ActiveRunID is empty when the Session has no active Run.
	ActiveRunID                                     string
	SourceTimezone, ReviewTimezone                  string
	DeclaredPositionMode, DataPolicyVersion         string
	VersionSetJSON                                  string
	HasNativeOrigin                                 bool
	Venue, ProductFamily, SettlementAsset, BookMode string
}

type ValidationClaim struct {
	New         bool
	SessionID   importing.ID
	Fingerprint string
}

// ValidationPins is the pin stored when the Session was created, re-read with its archive bytes verified.
// It never comes from the current configuration.
type ValidationPins struct {
	Policy          importing.Policy
	Versions        importing.Versions
	VersionsJSON    string
	Origin          pinport.NativeOrigin
	InstrumentsJSON string
}

type ValidationArtifact struct {
	ID                                  int64
	Role, ContentType                   string
	ByteSize                            int64
	SHA256, DialectCandidate, Retention string
	RawExpiresAt                        time.Time
}
