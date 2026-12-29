package port

import (
	"context"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/domain"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/versionset"
)

// ImportValidationStore is one transaction's admission of a Run. The caller has already taken the
// transition gate and the Member lock; the methods follow the lock order Account → Book → Session → Artifact.
// Its key methods and InsertAdmission belong to the operation the store was made for.
type ImportValidationStore interface {
	ValidationBook(context.Context, ident.OwnerID, ident.SessionID) (ident.BookID, error)
	LockValidationScope(context.Context, ident.OwnerID, ident.BookID, ident.SessionID) (ValidationScope, error)
	ClaimValidationKey(context.Context, ident.OwnerID, string, string) (ValidationClaim, error)
	ActiveRunIsCurrent(context.Context, ValidationScope) (bool, error)
	LoadValidationPins(context.Context, ValidationScope) (ValidationPins, error)
	LockValidationArtifacts(context.Context, ValidationScope) ([]ValidationArtifact, error)
	InsertAdmission(context.Context, ValidationScope, normalizationrun.Admission) error
	CompleteValidationKey(context.Context, ident.OwnerID, string, ident.SessionID) error
	ValidationView(context.Context, ValidationScope, time.Time) (importsession.SessionView, error)
}

// ImportRetryStore is one transaction's admission of an explicit retry (ADR-110). It locks and reads the Session as a
// validation does and adds the failure that the retry follows.
type ImportRetryStore interface {
	ImportValidationStore
	// FailureRetryable is the value stored when the Session failed. It is not judged again.
	FailureRetryable(context.Context, ValidationScope) (bool, error)
	// LoadFailedRun reads the active Run of a failed Session, which nothing changes while the Session is locked.
	LoadFailedRun(context.Context, ValidationScope) (normalizationrun.PreviousRun, error)
}

// ValidationScope is the locked Session with the Book facts the admission is checked against.
type ValidationScope struct {
	Owner               ident.OwnerID
	ID                  ident.SessionID
	BookID              ident.BookID
	Status              domain.Status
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
	SessionID   ident.SessionID
	Fingerprint string
}

// ValidationPins is the pin stored when the Session was created, re-read with its archive bytes verified.
// It never comes from the current configuration.
type ValidationPins struct {
	Policy          domain.Policy
	Versions        versionset.Versions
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
