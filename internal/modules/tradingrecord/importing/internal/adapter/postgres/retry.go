package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importretry"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
)

var _ port.ImportRetryStore = RetryStore{}

const retryOperation = "retryTradingImportSession"

// RetryStore admits an explicit retry (ADR-110). It keeps the locks and reads of the validation admission and
// replaces what belongs to the operation: the key namespace, the status the Session leaves and the audit event.
type RetryStore struct{ *Store }

func (s RetryStore) ClaimValidationKey(ctx context.Context, owner ident.OwnerID, key, fingerprint string) (port.ValidationClaim, error) {
	return s.claimRunKey(ctx, retryOperation, owner, key, fingerprint)
}

func (s RetryStore) CompleteValidationKey(ctx context.Context, owner ident.OwnerID, key string, id ident.SessionID) error {
	return s.completeRunKey(ctx, retryOperation, owner, key, id)
}

func (s RetryStore) InsertAdmission(ctx context.Context, scope port.ValidationScope, a normalizationrun.Admission) error {
	return s.insertRun(ctx, scope, a, domain.ProcessingFailed, "EXPLICIT_RETRY")
}

func (s RetryStore) FailureRetryable(ctx context.Context, scope port.ValidationScope) (bool, error) {
	var retryable *bool
	if err := s.scope.Scan(ctx, s.pool, `
SELECT failure_retryable FROM trading_import_sessions WHERE id=$1 AND owner_member_id=$2`,
		[]any{int64(scope.ID), int64(scope.Owner)}, &retryable); err != nil {
		return false, safe(err)
	}
	if retryable == nil {
		return false, importretry.ErrIntegrity
	}
	return *retryable, nil
}

func (s RetryStore) LoadFailedRun(ctx context.Context, scope port.ValidationScope) (normalizationrun.PreviousRun, error) {
	if scope.ActiveRunID == "" {
		return normalizationrun.PreviousRun{}, importretry.ErrIntegrity
	}

	run := normalizationrun.PreviousRun{ID: scope.ActiveRunID}
	run.BookID, run.SessionID = int64(scope.BookID), int64(scope.ID)
	err := s.scope.Scan(ctx, s.pool, `
SELECT input_fingerprint,logical_key,input_json::text,COALESCE(input_identity_json::text,''),instrument_terms_json::text,
  target_version_set_json::text,data_policy_version,deletion_generation,
  result_schema_version,result_hash_specification_version
FROM trading_normalization_runs
WHERE id=$4::uuid AND import_session_id=$1 AND owner_member_id=$2 AND trading_book_id=$3 AND status='TERMINAL_FAILURE'`,
		[]any{int64(scope.ID), int64(scope.Owner), int64(scope.BookID), scope.ActiveRunID},
		&run.InputFingerprint, &run.LogicalKey, &run.InputJSON, &run.IdentityJSON, &run.InstrumentTermsJSON,
		&run.TargetVersionSetJSON, &run.DataPolicyVersion, &run.Generation,
		&run.ResultPin.SchemaVersion, &run.ResultPin.HashSpecificationVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return normalizationrun.PreviousRun{}, importretry.ErrIntegrity
	}
	if err != nil {
		return normalizationrun.PreviousRun{}, safe(err)
	}
	return run, nil
}
