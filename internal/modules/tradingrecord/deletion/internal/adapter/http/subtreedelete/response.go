package subtreedelete

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"
)

type receiptData struct {
	id, targetID                int64
	requestedScope, state       string
	affected                    affectedResources
	requestedAt, revokedAt      time.Time
	updatedAt, backupPurgeDueAt time.Time
	completedAt                 *time.Time
	failureCode                 *string
	components                  []string
}

var errReceiptIntegrity = errors.New("invalid subtree deletion receipt")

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

func marshalReceipt(target subtree, id string, receipt receiptData) ([]byte, error) {
	if receipt.id <= 0 || receipt.targetID <= 0 || strconv.FormatInt(receipt.targetID, 10) != id ||
		receipt.requestedAt.IsZero() || receipt.revokedAt.IsZero() ||
		receipt.updatedAt.IsZero() || receipt.backupPurgeDueAt.IsZero() {
		return nil, errReceiptIntegrity
	}
	switch receipt.state {
	case "REQUESTED", "CANCELLING_JOBS", "PURGING_PRIMARY", "PURGING_OBJECTS", "COMPLETED", "FAILED":
	default:
		return nil, errReceiptIntegrity
	}

	resources := receipt.affected
	switch resources.SnapshotStatus {
	case "", "LEGACY_PARTIAL", "REQUEST_TIME_SNAPSHOT":
	default:
		return nil, errReceiptIntegrity
	}
	scope := target.scope
	if target.legacyScope != "" {
		if receipt.requestedScope != target.scope && receipt.requestedScope != target.legacyScope {
			return nil, errReceiptIntegrity
		}
		scope = receipt.requestedScope
	}
	retryable := receipt.state != "COMPLETED" && receipt.state != "FAILED"
	body := receiptResponse{
		ID: strconv.FormatInt(receipt.id, 10), TargetType: target.targetType, TargetID: id,
		RequestedScope: scope, State: receipt.state, AffectedResources: resources,
		RevokedAt:                 receipt.revokedAt.UTC(),
		PrimaryPurgeStatus:        componentProgress(receipt, true, "PRIMARY_DATA", "DERIVED_RESULTS"),
		ObjectPurgeStatus:         componentProgress(receipt, false, "RAW_OBJECTS", "RAW_KEYS", "TEMPORARY_COPIES"),
		ComputeRuntimePurgeStatus: componentProgress(receipt, false, "COMPUTE_RUNTIME"),
		BackupPurgeStatus:         "IN_PROGRESS", BackupPurgeDueAt: receipt.backupPurgeDueAt.UTC(),
		Retryable: retryable, RequestedAt: receipt.requestedAt.UTC(), UpdatedAt: receipt.updatedAt.UTC(),
	}
	if receipt.completedAt != nil {
		at := receipt.completedAt.UTC()
		body.CompletedAt = &at
	}
	if receipt.failureCode != nil {
		message, ok := failureMessage(*receipt.failureCode)
		if !ok {
			return nil, errReceiptIntegrity
		}
		body.Failure = &failureResponse{Code: *receipt.failureCode, Message: message, Retryable: retryable}
	}

	return json.Marshal(body)
}

// Keep the existing subtree projection. Completion is based on verified
// checkpoints of every required component in the group.
func componentProgress(receipt receiptData, primary bool, components ...string) string {
	complete := true
	for _, component := range components {
		if !slices.Contains(receipt.components, component) {
			complete = false
			break
		}
	}
	switch {
	case complete:
		return "COMPLETED"
	case receipt.state == "FAILED":
		return "FAILED"
	case receipt.state == "REQUESTED" || primary && receipt.state == "CANCELLING_JOBS":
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
