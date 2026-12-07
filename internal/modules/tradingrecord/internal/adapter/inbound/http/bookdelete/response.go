package bookdelete

import (
	"encoding/json"
	"slices"
	"strconv"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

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
	BackupPurgeDueAt          time.Time         `json:"backupPurgeDueAt"`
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

func marshalReceipt(bookID string, receipt command.Receipt) ([]byte, error) {
	if receipt.ID <= 0 || receipt.BookID <= 0 || strconv.FormatInt(receipt.BookID, 10) != bookID ||
		receipt.RequestedAt.IsZero() || receipt.RevokedAt.IsZero() ||
		receipt.UpdatedAt.IsZero() || receipt.BackupPurgeDueAt.IsZero() {
		return nil, command.ErrIntegrity
	}
	switch receipt.State {
	case "REQUESTED", "CANCELLING_JOBS", "PURGING_PRIMARY", "PURGING_OBJECTS", "COMPLETED", "FAILED":
	default:
		return nil, command.ErrIntegrity
	}

	resources := affectedResources(receipt.Affected)
	switch resources.SnapshotStatus {
	case "", "LEGACY_PARTIAL", "REQUEST_TIME_SNAPSHOT":
	default:
		return nil, command.ErrIntegrity
	}
	retryable := receipt.State != "COMPLETED" && receipt.State != "FAILED"
	body := receiptResponse{
		ID: strconv.FormatInt(receipt.ID, 10), TargetType: "TRADING_BOOK", TargetID: bookID,
		RequestedScope: "BOOK_SUBTREE", State: receipt.State, AffectedResources: resources,
		RevokedAt:                 receipt.RevokedAt.UTC(),
		PrimaryPurgeStatus:        componentProgress(receipt, true, "PRIMARY_DATA", "DERIVED_RESULTS"),
		ObjectPurgeStatus:         componentProgress(receipt, false, "RAW_OBJECTS", "RAW_KEYS", "TEMPORARY_COPIES"),
		ComputeRuntimePurgeStatus: componentProgress(receipt, false, "COMPUTE_RUNTIME"),
		BackupPurgeStatus:         "IN_PROGRESS", BackupPurgeDueAt: receipt.BackupPurgeDueAt.UTC(),
		Retryable: retryable, RequestedAt: receipt.RequestedAt.UTC(), UpdatedAt: receipt.UpdatedAt.UTC(),
	}
	if receipt.CompletedAt != nil {
		at := receipt.CompletedAt.UTC()
		body.CompletedAt = &at
	}
	if receipt.FailureCode != nil {
		message, ok := failureMessage(*receipt.FailureCode)
		if !ok {
			return nil, command.ErrIntegrity
		}
		body.Failure = &failureResponse{Code: *receipt.FailureCode, Message: message, Retryable: retryable}
	}

	return json.Marshal(body)
}

// Keep the existing Book subtree projection. Completion is based on verified
// checkpoints of every required component in the group.
func componentProgress(receipt command.Receipt, primary bool, components ...string) string {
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
	case receipt.State == "REQUESTED" || primary && receipt.State == "CANCELLING_JOBS":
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
