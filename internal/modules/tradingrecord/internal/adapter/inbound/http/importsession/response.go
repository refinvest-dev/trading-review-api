package importsession

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
)

type sessionResponse struct {
	ID                    string             `json:"id"`
	BookID                string             `json:"tradingBookId"`
	SourceTimezone        string             `json:"sourceTimezone"`
	ReviewTimezone        string             `json:"reviewTimezone"`
	DeclaredPositionMode  string             `json:"declaredPositionMode"`
	Status                string             `json:"status"`
	Artifacts             []artifactResponse `json:"artifacts"`
	DataPolicyVersion     string             `json:"dataPolicyVersion"`
	RetentionPolicy       string             `json:"retentionPolicy"`
	MaskingPolicyVersion  string             `json:"maskingPolicyVersion"`
	EvidenceRetention     string             `json:"evidenceRetention"`
	DeletionPolicyVersion string             `json:"deletionPolicyVersion"`
	Versions              json.RawMessage    `json:"versions"`
	CreatedAt             time.Time          `json:"createdAt"`
	ValidationStartedAt   *time.Time         `json:"validationStartedAt"`
	UploadedRoles         []string           `json:"uploadedArtifactRoles"`
	MissingRoles          []string           `json:"missingArtifactRoles"`
	CanValidate           bool               `json:"canValidate"`
	Failure               *failureResponse   `json:"failure"`
	CompletedAt           *time.Time         `json:"completedAt"`
	QualitySummary        json.RawMessage    `json:"qualitySummary"`
	LedgerRevisionID      *string            `json:"createdLedgerRevisionId"`
}

type artifactResponse struct {
	ID                  string     `json:"id"`
	SessionID           string     `json:"importSessionId"`
	Role                string     `json:"role"`
	Filename            *string    `json:"filename"`
	ContentType         string     `json:"contentType"`
	ByteSize            int64      `json:"byteSize"`
	SHA256              string     `json:"sha256"`
	DialectCandidate    string     `json:"dialectCandidate"`
	DetectedDialect     *string    `json:"detectedDialect"`
	SchemaFingerprint   *string    `json:"schemaFingerprint"`
	UploadStatus        string     `json:"uploadStatus"`
	RetentionStatus     string     `json:"retentionStatus"`
	RawReparseAvailable bool       `json:"rawReparseAvailable"`
	Coverage            *struct{}  `json:"coverage"`
	RawExpiresAt        time.Time  `json:"rawExpiresAt"`
	UploadedAt          time.Time  `json:"uploadedAt"`
	DeletedAt           *time.Time `json:"deletedAt"`
}

type failureResponse struct {
	Code       string    `json:"code"`
	Retryable  bool      `json:"retryable"`
	UserAction string    `json:"userAction"`
	OccurredAt time.Time `json:"occurredAt"`
}

func writeResult(ctx context.Context, w http.ResponseWriter, r *http.Request, traceID, book string, view query.SessionView) {
	if view.TradingBookID != book {
		writeError(w, r, traceID, command.ErrIntegrity)
		return
	}

	data, err := marshalSession(view)
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}
	if err := ctx.Err(); err != nil {
		writeError(w, r, traceID, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	w.Write(data)
}

func marshalSession(view query.SessionView) ([]byte, error) {
	dto, err := toResponse(view)
	if err != nil {
		return nil, err
	}

	body, err := json.Marshal(dto)
	if err != nil {
		return nil, query.ErrIntegrity
	}
	return body, nil
}

func toResponse(view query.SessionView) (sessionResponse, error) {
	if !canonicalID(view.ID) || !canonicalID(view.TradingBookID) || view.CreatedAt.IsZero() ||
		view.DeclaredPositionMode != "ONE_WAY" || view.EvidenceRetention != "BOOK_LIFECYCLE" ||
		view.SourceTimezone == "" || view.ReviewTimezone == "" || view.DataPolicyVersion == "" ||
		view.RetentionPolicy == "" || view.MaskingPolicyVersion == "" || view.DeletionPolicyVersion == "" ||
		!jsonObject(view.Versions) || len(view.Artifacts) > 2 {
		return sessionResponse{}, command.ErrIntegrity
	}

	switch view.Status {
	case "RECEIVED", "VALIDATING":
	case "ACCEPTED":
		if view.CompletedAt == nil || view.CreatedLedgerRevisionID == nil || *view.CreatedLedgerRevisionID == "" || !jsonObject(view.QualitySummary) {
			return sessionResponse{}, command.ErrIntegrity
		}
	case "REJECTED", "PROCESSING_FAILED":
		if view.CompletedAt == nil || view.Failure == nil {
			return sessionResponse{}, command.ErrIntegrity
		}
	default:
		return sessionResponse{}, command.ErrIntegrity
	}

	dto := sessionResponse{
		ID: view.ID, BookID: view.TradingBookID, SourceTimezone: view.SourceTimezone, ReviewTimezone: view.ReviewTimezone,
		DeclaredPositionMode: view.DeclaredPositionMode, Status: view.Status, DataPolicyVersion: view.DataPolicyVersion,
		RetentionPolicy: view.RetentionPolicy, MaskingPolicyVersion: view.MaskingPolicyVersion, EvidenceRetention: view.EvidenceRetention,
		DeletionPolicyVersion: view.DeletionPolicyVersion, Versions: view.Versions, CreatedAt: view.CreatedAt.UTC(),
		ValidationStartedAt: view.ValidationStartedAt, CompletedAt: view.CompletedAt, QualitySummary: view.QualitySummary,
		LedgerRevisionID: view.CreatedLedgerRevisionID, CanValidate: view.CanValidate,
		Artifacts:     make([]artifactResponse, 0, len(view.Artifacts)),
		UploadedRoles: append([]string{}, view.UploadedArtifactRoles...), MissingRoles: append([]string{}, view.MissingArtifactRoles...),
	}
	for _, artifact := range view.Artifacts {
		projected, err := projectArtifact(artifact, view.ID)
		if err != nil {
			return sessionResponse{}, err
		}
		dto.Artifacts = append(dto.Artifacts, projected)
	}
	if view.Failure != nil {
		dto.Failure = &failureResponse{Code: view.Failure.Code, Retryable: view.Failure.Retryable,
			UserAction: view.Failure.UserAction, OccurredAt: view.Failure.OccurredAt.UTC()}
	}
	return dto, nil
}

func projectArtifact(artifact query.ArtifactView, sessionID string) (artifactResponse, error) {
	if !canonicalID(artifact.ID) || artifact.ImportSessionID != sessionID {
		return artifactResponse{}, query.ErrIntegrity
	}
	return artifactResponse{
		ID: artifact.ID, SessionID: artifact.ImportSessionID, Role: artifact.Role, Filename: artifact.Filename,
		ContentType: artifact.ContentType, ByteSize: artifact.ByteSize, SHA256: artifact.SHA256,
		DialectCandidate: artifact.DialectCandidate, UploadStatus: "UPLOADED", RetentionStatus: artifact.RetentionStatus,
		RawReparseAvailable: artifact.RawReparseAvailable, RawExpiresAt: artifact.RawExpiresAt.UTC(),
		UploadedAt: artifact.UploadedAt.UTC(), DeletedAt: artifact.DeletedAt,
	}, nil
}

func jsonObject(data []byte) bool {
	data = bytes.TrimSpace(data)
	return len(data) > 0 && data[0] == '{' && json.Valid(data)
}
