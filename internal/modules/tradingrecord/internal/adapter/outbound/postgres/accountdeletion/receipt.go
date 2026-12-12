package accountdeletion

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
)

const operation = "deleteTradingAccount"

var safeFailureCode = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,79}$`)

func fingerprint(id int64) string {
	decimal := strconv.FormatInt(id, 10)
	digest := sha256.Sum256([]byte(strconv.Itoa(len(decimal)) + "\x00" + decimal))
	return hex.EncodeToString(digest[:])
}

func (s Store) replay(ctx context.Context, cmd accountdelete.Command) (*accountdelete.Receipt, error) {
	var readCommitted bool
	err := s.scope.Scan(ctx, s.pool, "SELECT current_setting('transaction_isolation')='read committed'", nil, &readCommitted)
	if err != nil {
		return nil, unavailable(err)
	}
	if !readCommitted {
		return nil, accountdelete.ErrUnavailable
	}

	_, err = s.scope.Exec(ctx, s.pool, `
SELECT pg_advisory_xact_lock(hashtextextended(
    concat_ws('|','trading_idempotency'::regclass::oid::text,$1::text,$2::bigint::text,$3::text),0
))`, operation, cmd.OwnerID, cmd.Key)
	if err != nil {
		return nil, unavailable(err)
	}

	var requestID *int64
	var storedFingerprint string
	err = s.scope.Scan(ctx, s.pool, `
SELECT resource_id,payload_fingerprint FROM trading_idempotency
WHERE owner_member_id=$1 AND operation_id=$2 AND request_key=$3 FOR UPDATE`,
		[]any{cmd.OwnerID, operation, cmd.Key}, &requestID, &storedFingerprint)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, unavailable(err)
	}
	if requestID == nil || *requestID <= 0 || len(storedFingerprint) != 2*sha256.Size {
		return nil, accountdelete.ErrIntegrity
	}
	decoded, err := hex.DecodeString(storedFingerprint)
	if err != nil || hex.EncodeToString(decoded) != storedFingerprint {
		return nil, accountdelete.ErrIntegrity
	}
	if storedFingerprint != fingerprint(cmd.AccountID) {
		return nil, accountdelete.ErrConflict
	}

	receipt, err := s.loadReceipt(ctx, cmd, *requestID)
	if err != nil {
		return nil, err
	}
	return &receipt, nil
}

func (s Store) loadReceipt(ctx context.Context, cmd accountdelete.Command, requestID int64) (accountdelete.Receipt, error) {
	var r accountdelete.Receipt
	var valid bool
	err := s.scope.Scan(ctx, s.pool, `
SELECT r.id,r.target_id,r.deletion_generation,r.state,r.account_count,r.book_count,r.import_session_count,
    r.artifact_count,r.ledger_revision_count,r.analysis_run_count,r.reprocessing_run_count,r.count_snapshot_status,
    r.requested_at,r.revoked_at,r.updated_at,r.backup_purge_due_at,r.completed_at,r.failure_code,
    ARRAY(SELECT c.component FROM trading_deletion_checkpoints c WHERE c.request_id=r.id ORDER BY c.component),
    NOT EXISTS(SELECT 1 FROM trading_deletion_checkpoints c WHERE c.request_id=r.id
        AND (NOT isfinite(c.verified_at) OR c.verified_at NOT BETWEEN r.requested_at AND r.updated_at))
FROM trading_deletion_requests r
WHERE r.id=$1 AND r.owner_member_id=$2 AND r.target_type='TRADING_ACCOUNT'
    AND r.target_id=$3 AND r.requested_scope='ACCOUNT_SUBTREE' AND r.remediation_of IS NULL`,
		[]any{requestID, cmd.OwnerID, cmd.AccountID},
		&r.ID, &r.AccountID, &r.Generation, &r.State, &r.Affected.Accounts, &r.Affected.Books, &r.Affected.ImportSessions,
		&r.Affected.Artifacts, &r.Affected.LedgerRevisions, &r.Affected.AnalysisRuns, &r.Affected.ReprocessingRuns, &r.Affected.SnapshotStatus,
		&r.RequestedAt, &r.RevokedAt, &r.UpdatedAt, &r.BackupPurgeDueAt, &r.CompletedAt, &r.FailureCode,
		&r.VerifiedComponents, &valid)
	if errors.Is(err, pgx.ErrNoRows) {
		return accountdelete.Receipt{}, accountdelete.ErrIntegrity
	}
	if err != nil {
		return accountdelete.Receipt{}, unavailable(err)
	}
	if !valid || !validReceipt(r) {
		return accountdelete.Receipt{}, accountdelete.ErrIntegrity
	}
	return r, nil
}

func validReceipt(r accountdelete.Receipt) bool {
	a := r.Affected
	if r.Generation <= 0 || a.Accounts < 0 || a.Books < 0 || a.ImportSessions < 0 ||
		a.Artifacts < 0 || a.LedgerRevisions < 0 || a.AnalysisRuns < 0 || a.ReprocessingRuns < 0 ||
		(a.SnapshotStatus != "LEGACY_PARTIAL" && (a.SnapshotStatus != "REQUEST_TIME_SNAPSHOT" || a.Accounts != 1)) ||
		r.RequestedAt.IsZero() || r.RevokedAt.IsZero() ||
		r.UpdatedAt.Before(r.RequestedAt) || r.UpdatedAt.Before(r.RevokedAt) ||
		!r.BackupPurgeDueAt.After(r.RequestedAt) || (r.FailureCode != nil && !safeFailureCode.MatchString(*r.FailureCode)) {
		return false
	}

	switch r.State {
	case "REQUESTED", "CANCELLING_JOBS", "PURGING_PRIMARY", "PURGING_OBJECTS":
		return r.CompletedAt == nil
	case "FAILED":
		return r.CompletedAt == nil && r.FailureCode != nil
	case "COMPLETED":
		return r.FailureCode == nil && r.CompletedAt != nil && !r.CompletedAt.Before(r.RequestedAt) &&
			!r.CompletedAt.Before(r.RevokedAt) && !r.CompletedAt.After(r.UpdatedAt)
	default:
		return false
	}
}
