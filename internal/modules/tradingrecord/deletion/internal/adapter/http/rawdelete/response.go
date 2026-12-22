package rawdelete

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
)

var errReceiptIntegrity = errors.New("invalid Raw-only deletion receipt")

// receiptResponse is the existing DeletionRequest shape for RAW_ONLY. Primary
// and backup purge do not apply to one source artifact, so no due time exists.
type receiptResponse struct {
	ID                        string            `json:"id"`
	TargetType                string            `json:"targetType"`
	TargetID                  string            `json:"targetId"`
	RequestedScope            string            `json:"requestedScope"`
	State                     string            `json:"state"`
	AffectedResources         affectedResources `json:"affectedResources"`
	RevokedAt                 time.Time         `json:"revokedAt"`
	PrimaryPurgeStatus        string            `json:"primaryPurgeStatus"`
	ObjectPurgeStatus         string            `json:"objectPurgeStatus"`
	ComputeRuntimePurgeStatus string            `json:"computeRuntimePurgeStatus"`
	BackupPurgeStatus         string            `json:"backupPurgeStatus"`
	Retryable                 bool              `json:"retryable"`
	RequestedAt               time.Time         `json:"requestedAt"`
	StartedAt                 *time.Time        `json:"startedAt"`
	UpdatedAt                 time.Time         `json:"updatedAt"`
	CompletedAt               *time.Time        `json:"completedAt"`
	Failure                   *failureResponse  `json:"failure"`
}

type affectedResources struct {
	Accounts         int64  `json:"accounts"`
	Books            int64  `json:"books"`
	ImportSessions   int64  `json:"importSessions"`
	Artifacts        int64  `json:"artifacts"`
	LedgerRevisions  int64  `json:"ledgerRevisions"`
	AnalysisRuns     int64  `json:"analysisRuns"`
	ReprocessingRuns int64  `json:"reprocessingRuns"`
	SnapshotStatus   string `json:"snapshotStatus,omitempty"`
}

type failureResponse struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

func marshalReceipt(id string, receipt artifactdelete.Receipt) ([]byte, error) {
	if receipt.ID <= 0 || receipt.ArtifactID <= 0 || strconv.FormatInt(receipt.ArtifactID, 10) != id ||
		receipt.RequestedAt.IsZero() || receipt.RevokedAt.IsZero() || receipt.UpdatedAt.IsZero() {
		return nil, errReceiptIntegrity
	}
	switch receipt.State {
	case "REQUESTED", "CANCELLING_JOBS", "PURGING_PRIMARY", "PURGING_OBJECTS", "COMPLETED", "FAILED":
	default:
		return nil, errReceiptIntegrity
	}
	resources := receipt.Affected
	switch resources.SnapshotStatus {
	case "", "LEGACY_PARTIAL", "REQUEST_TIME_SNAPSHOT":
	default:
		return nil, errReceiptIntegrity
	}

	retryable := receipt.State != "COMPLETED" && receipt.State != "FAILED"
	body := receiptResponse{
		ID: strconv.FormatInt(receipt.ID, 10), TargetType: "TRADING_SOURCE_ARTIFACT", TargetID: id,
		RequestedScope: "RAW_ONLY", State: receipt.State,
		AffectedResources: affectedResources{
			Accounts: resources.Accounts, Books: resources.Books, ImportSessions: resources.ImportSessions,
			Artifacts: resources.Artifacts, LedgerRevisions: resources.LedgerRevisions,
			AnalysisRuns: resources.AnalysisRuns, ReprocessingRuns: resources.ReprocessingRuns,
			SnapshotStatus: resources.SnapshotStatus,
		},
		RevokedAt:                 receipt.RevokedAt.UTC(),
		PrimaryPurgeStatus:        "NOT_APPLICABLE",
		ObjectPurgeStatus:         componentProgress(receipt, "RAW_OBJECTS", "RAW_KEYS", "TEMPORARY_COPIES"),
		ComputeRuntimePurgeStatus: componentProgress(receipt, "COMPUTE_RUNTIME"),
		BackupPurgeStatus:         "NOT_APPLICABLE",
		Retryable:                 retryable, RequestedAt: receipt.RequestedAt.UTC(), UpdatedAt: receipt.UpdatedAt.UTC(),
	}
	if receipt.CompletedAt != nil {
		at := receipt.CompletedAt.UTC()
		body.CompletedAt = &at
	}
	if receipt.FailureCode != nil {
		message, ok := failureMessage(*receipt.FailureCode)
		if !ok {
			return nil, errReceiptIntegrity
		}
		body.Failure = &failureResponse{Code: *receipt.FailureCode, Message: message, Retryable: retryable}
	}

	return json.Marshal(body)
}

// A component is complete only when every verified checkpoint in its group exists.
func componentProgress(receipt artifactdelete.Receipt, components ...string) string {
	complete := true
	for _, component := range components {
		if !slices.Contains(receipt.VerifiedComponents, component) {
			complete = false
			break
		}
	}
	switch {
	case complete:
		return "COMPLETED"
	case receipt.State == "FAILED":
		return "FAILED"
	case receipt.State == "REQUESTED":
		return "NOT_STARTED"
	default:
		return "IN_PROGRESS"
	}
}

func failureMessage(code string) (string, bool) {
	switch code {
	case "DELETION_PARTIALLY_COMPLETED":
		return "일부 정리가 완료되지 않았습니다.", true
	case "ARTIFACT_DELETION_FAILED", "DERIVED_DATA_DELETION_FAILED", "DELETION_BLOCKED_BY_ACTIVE_JOB",
		"BACKUP_PURGE_PENDING", "TEMPORARY_DEPENDENCY_FAILURE", "INTERNAL_ERROR":
		return "삭제를 완료할 수 없습니다.", true
	default:
		return "", false
	}
}
