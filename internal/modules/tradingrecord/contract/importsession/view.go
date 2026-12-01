package importsession

import (
	"encoding/json"
	"time"
)

// SessionView is the current read projection. Transport adapters map it to their DTOs.
type SessionView struct {
	ID, TradingBookID                           string
	SourceTimezone, ReviewTimezone              string
	DeclaredPositionMode, Status                string
	DataPolicyVersion, RetentionPolicy          string
	MaskingPolicyVersion, EvidenceRetention     string
	DeletionPolicyVersion                       string
	Versions                                    json.RawMessage
	CreatedAt                                   time.Time
	ValidationStartedAt, CompletedAt            *time.Time
	Artifacts                                   []ArtifactView
	UploadedArtifactRoles, MissingArtifactRoles []string
	CanValidate                                 bool
	Failure                                     *FailureView
	QualitySummary                              json.RawMessage
	CreatedLedgerRevisionID                     *string
}

type ArtifactView struct {
	ID, ImportSessionID      string
	Role                     string
	Filename                 *string
	ContentType              string
	ByteSize                 int64
	SHA256, DialectCandidate string
	RetentionStatus          string
	RawReparseAvailable      bool
	RawExpiresAt, UploadedAt time.Time
	DeletedAt                *time.Time
}

type FailureView struct {
	Code, UserAction string
	Retryable        bool
	OccurredAt       time.Time
}
