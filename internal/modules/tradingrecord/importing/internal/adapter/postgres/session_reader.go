package postgres

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/importpins"
	pins "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/strictjson"
)

type SessionReader struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func NewSessionReader(pool *pgxpool.Pool, scope *database.Scope) *SessionReader {
	return &SessionReader{pool: pool, scope: scope}
}

type sessionProjection struct {
	importsession.SessionView
	VersionText string
}

// Bounds the stored quality projection before transferring it from PostgreSQL.
const maxQualityBytes = 1 << 20

// GetForBook is used after Create to verify the original request's Book binding.
func (r *SessionReader) GetForBook(ctx context.Context, owner, book, session int64, now time.Time) (importsession.SessionView, error) {
	if book <= 0 {
		return importsession.SessionView{}, importsession.ErrIntegrity
	}

	return r.read(ctx, owner, &book, session, now)
}

// GetByID resolves the owning Book in the same statement that reads the Session.
func (r *SessionReader) GetByID(ctx context.Context, owner account.OwnerID, session importing.ID, now time.Time) (importsession.SessionView, error) {
	return r.read(ctx, int64(owner), nil, int64(session), now)
}

func (r *SessionReader) read(ctx context.Context, owner int64, book *int64, session int64, now time.Time) (importsession.SessionView, error) {
	if r == nil || owner <= 0 || session <= 0 || now.IsZero() {
		return importsession.SessionView{}, importsession.ErrIntegrity
	}

	var state string
	var raw []byte
	err := r.scope.Scan(ctx, r.pool, currentSessionSQL,
		[]any{owner, book, session, now.UTC(), pins.MaxPinBytes, maxQualityBytes}, &state, &raw)
	if err != nil {
		return importsession.SessionView{}, safe(err)
	}
	switch state {
	case "gone":
		return importsession.SessionView{}, importsession.ErrDeleted
	case "missing":
		return importsession.SessionView{}, importsession.ErrNotFound
	case "current":
		return decodeSessionProjection(raw)
	default:
		return importsession.SessionView{}, importsession.ErrIntegrity
	}
}

func decodeSessionProjection(raw []byte) (importsession.SessionView, error) {
	var row sessionProjection
	if err := json.Unmarshal(raw, &row); err != nil {
		return importsession.SessionView{}, importsession.ErrIntegrity
	}
	view := row.SessionView
	policy := importing.Policy{
		DataPolicyVersion: view.DataPolicyVersion, RetentionPolicy: view.RetentionPolicy,
		MaskingPolicyVersion: view.MaskingPolicyVersion, EvidenceRetention: view.EvidenceRetention,
		DeletionPolicyVersion: view.DeletionPolicyVersion,
	}
	// A stored public pin is decoded for shape and returned verbatim. This grants no approval to execute it.
	if _, err := importpins.Decode(policy, row.VersionText); err != nil {
		return importsession.SessionView{}, importsession.ErrIntegrity
	}
	view.Versions = json.RawMessage(row.VersionText)
	if view.CreatedAt.IsZero() || view.CreatedAt.Year() < 1 || view.CreatedAt.Year() > 9999 ||
		view.SourceTimezone == "" || view.ReviewTimezone == "" || view.DeclaredPositionMode != "ONE_WAY" {
		return importsession.SessionView{}, importsession.ErrIntegrity
	}
	view.CreatedAt = view.CreatedAt.UTC()
	for _, timestamp := range []*time.Time{view.ValidationStartedAt, view.CompletedAt} {
		if timestamp != nil {
			if timestamp.Before(view.CreatedAt) || timestamp.Year() > 9999 {
				return importsession.SessionView{}, importsession.ErrIntegrity
			}
			*timestamp = timestamp.UTC()
		}
	}
	if err := validateOutcome(&view); err != nil {
		return importsession.SessionView{}, err
	}
	if err := projectArtifactRoles(&view); err != nil {
		return importsession.SessionView{}, err
	}
	return view, nil
}

func validateOutcome(view *importsession.SessionView) error {
	hasQuality := len(view.QualitySummary) > 0 && string(view.QualitySummary) != "null"
	if !hasQuality {
		view.QualitySummary = nil
	}
	switch view.Status {
	case "RECEIVED", "VALIDATING":
		if view.Failure != nil || view.CompletedAt != nil || view.CreatedLedgerRevisionID != nil || hasQuality {
			return importsession.ErrIntegrity
		}
	case "ACCEPTED":
		if view.CreatedLedgerRevisionID == nil || view.CompletedAt == nil || view.Failure != nil || !hasQuality || !validQuality(view.QualitySummary) {
			return importsession.ErrIntegrity
		}
	case "REJECTED", "PROCESSING_FAILED":
		if view.Failure == nil || view.CompletedAt == nil || view.Failure.Code == "" || view.Failure.UserAction == "" ||
			view.Failure.OccurredAt.IsZero() || view.CreatedLedgerRevisionID != nil || hasQuality {
			return importsession.ErrIntegrity
		}
		view.Failure.OccurredAt = view.Failure.OccurredAt.UTC()
	default:
		return importsession.ErrIntegrity
	}
	return nil
}

func validQuality(raw []byte) bool {
	fields, err := strictjson.Object(raw, "qualityStatus", "rowCountsByArtifactRole", "ignoredNonTradingRowCounts",
		"validationIssues", "reconciliationStatusCounts", "capability", "excludedReasonCounts")
	if err != nil || len(fields) != 7 {
		return false
	}
	var qualityStatus string
	if json.Unmarshal(fields["qualityStatus"], &qualityStatus) != nil {
		return false
	}
	switch qualityStatus {
	case "PENDING", "ACCEPTABLE", "ACCEPTABLE_WITH_EXCLUSIONS", "REJECTED":
	default:
		return false
	}
	for _, name := range []string{"rowCountsByArtifactRole", "ignoredNonTradingRowCounts", "reconciliationStatusCounts", "excludedReasonCounts"} {
		var counts map[string]*int64
		if json.Unmarshal(fields[name], &counts) != nil || counts == nil {
			return false
		}
		for _, count := range counts {
			if count == nil || *count < 0 {
				return false
			}
		}
	}
	var capabilities []string
	if json.Unmarshal(fields["capability"], &capabilities) != nil || capabilities == nil {
		return false
	}
	var issues []json.RawMessage
	if json.Unmarshal(fields["validationIssues"], &issues) != nil || issues == nil {
		return false
	}
	for _, issue := range issues {
		fields, err := strictjson.Object(issue, "code", "severity", "artifactRole", "sourceRowNumber", "field")
		if err != nil {
			return false
		}
		var value struct {
			Code, Severity, ArtifactRole string
			Field                        *string
			SourceRowNumber              *int64
		}
		if json.Unmarshal(issue, &value) != nil || value.Code == "" ||
			(value.Severity != "WARNING" && value.Severity != "ERROR") ||
			(value.ArtifactRole != "TRADE_HISTORY" && value.ArtifactRole != "POSITION_HISTORY") ||
			(value.SourceRowNumber != nil && *value.SourceRowNumber <= 0) || len(fields) < 3 {
			return false
		}
	}
	return true
}

func projectArtifactRoles(view *importsession.SessionView) error {
	if view.Artifacts == nil || len(view.Artifacts) > 2 {
		return importsession.ErrIntegrity
	}
	roles := make(map[string]bool, len(view.Artifacts))
	for i := range view.Artifacts {
		artifact := &view.Artifacts[i]
		id, err := strconv.ParseInt(artifact.ID, 10, 64)
		digest, digestErr := hex.DecodeString(artifact.SHA256)
		if err != nil || id <= 0 || digestErr != nil || len(digest) != 32 || hex.EncodeToString(digest) != artifact.SHA256 ||
			(artifact.ContentType != "text/csv" && artifact.ContentType != "application/vnd.ms-excel") || artifact.DialectCandidate == "" ||
			artifact.ImportSessionID != view.ID || artifact.ByteSize <= 0 || artifact.ByteSize > 52428800 ||
			(artifact.Role != "TRADE_HISTORY" && artifact.Role != "POSITION_HISTORY") ||
			artifact.UploadedAt.IsZero() || artifact.RawExpiresAt.IsZero() {
			return importsession.ErrIntegrity
		}
		if _, duplicate := roles[artifact.Role]; duplicate {
			return importsession.ErrIntegrity
		}

		switch artifact.RetentionStatus {
		case "ACTIVE", "RETENTION_SCHEDULED", "DELETION_PENDING", "DELETED", "DELETION_FAILED":
		default:
			return importsession.ErrIntegrity
		}
		roles[artifact.Role] = artifact.RetentionStatus == "ACTIVE"
		artifact.UploadedAt = artifact.UploadedAt.UTC()
		artifact.RawExpiresAt = artifact.RawExpiresAt.UTC()
		if artifact.DeletedAt != nil {
			utc := artifact.DeletedAt.UTC()
			artifact.DeletedAt = &utc
		}
	}

	view.UploadedArtifactRoles = make([]string, 0, 2)
	view.MissingArtifactRoles = make([]string, 0, 2)
	for _, role := range []string{"POSITION_HISTORY", "TRADE_HISTORY"} {
		if roles[role] {
			view.UploadedArtifactRoles = append(view.UploadedArtifactRoles, role)
		} else {
			view.MissingArtifactRoles = append(view.MissingArtifactRoles, role)
		}
	}
	view.CanValidate = view.Status == "RECEIVED" && len(view.MissingArtifactRoles) == 0
	return nil
}
