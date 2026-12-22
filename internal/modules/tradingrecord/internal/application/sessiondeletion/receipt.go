package sessiondeletion

import (
	"regexp"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence/deletion"
)

var safeFailureCode = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,79}$`)

// validReceipt accepts both scope spellings and keeps legacy partial counts as
// they are. Exact counts are checked only for a request this code just stored.
func validReceipt(r deletion.SessionDeletionReceipt) bool {
	if r.TargetType != "TRADING_IMPORT_SESSION" || r.Generation <= 0 || !r.CheckpointsValid ||
		(r.RequestedScope != "IMPORT_SESSION_SUBTREE" && r.RequestedScope != "IMPORT_SUBTREE") {
		return false
	}

	a := r.Affected
	if a.Accounts < 0 || a.Books < 0 || a.ImportSessions < 0 || a.Artifacts < 0 ||
		a.LedgerRevisions < 0 || a.AnalysisRuns < 0 || a.ReprocessingRuns < 0 {
		return false
	}
	if a.SnapshotStatus != "REQUEST_TIME_SNAPSHOT" && a.SnapshotStatus != "LEGACY_PARTIAL" {
		return false
	}

	if r.RequestedAt.IsZero() || r.RevokedAt.IsZero() || r.UpdatedAt.Before(r.RequestedAt) ||
		r.UpdatedAt.Before(r.RevokedAt) || !r.BackupPurgeDueAt.After(r.RequestedAt) {
		return false
	}
	if r.FailureCode != nil && !safeFailureCode.MatchString(*r.FailureCode) {
		return false
	}

	switch r.State {
	case "COMPLETED":
		return r.FailureCode == nil && r.CompletedAt != nil && !r.CompletedAt.Before(r.RequestedAt) &&
			!r.CompletedAt.Before(r.RevokedAt) && !r.CompletedAt.After(r.UpdatedAt)
	case "FAILED":
		return r.CompletedAt == nil && r.FailureCode != nil
	case "REQUESTED", "CANCELLING_JOBS", "PURGING_PRIMARY", "PURGING_OBJECTS":
		return r.CompletedAt == nil
	default:
		return false
	}
}
