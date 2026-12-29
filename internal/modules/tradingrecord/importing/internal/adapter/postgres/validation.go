package postgres

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
)

var _ port.ImportValidationStore = (*Store)(nil)

const validateOperation = "validateTradingImportSession"

// Active Run states. A Session in VALIDATING must reference a Run in one of them.
const activeRunStates = `'DISPATCH_PENDING','SUBMITTED','RUNNING','RESULT_READY','PUBLISHING','RETRY_WAIT'`

// ValidationBook finds the owning Book without locking. The result is a hint the locked chain rechecks.
func (s *Store) ValidationBook(ctx context.Context, owner ident.OwnerID, session ident.SessionID) (ident.BookID, error) {
	return s.ArtifactBook(ctx, owner, session)
}

// LockValidationScope locks Account control → Account → Book → Session in the order Create, Upload and
// the deletion writers use, then rechecks tombstones and the pending-deletion mark.
func (s *Store) LockValidationScope(ctx context.Context, owner ident.OwnerID, parent ident.BookID, id ident.SessionID) (port.ValidationScope, error) {
	facts, err := s.LoadParentByBookID(ctx, owner, parent)
	if err != nil {
		return port.ValidationScope{}, err
	}

	scope := port.ValidationScope{
		Owner: owner, ID: id, BookID: parent,
		Venue: facts.Venue, ProductFamily: facts.ProductFamily, SettlementAsset: facts.SettlementAsset, BookMode: facts.PositionMode,
	}
	var (
		pending     bool
		activeRun   *string
		versionText *string
		versionSize *int32
	)
	rowErr := s.scope.Scan(ctx, s.pool, `
SELECT status, deletion_generation, deletion_pending, version, updated_at, active_normalization_run_id::text,
       COALESCE(source_timezone,''), COALESCE(review_timezone,''), declared_position_mode, data_policy_version,
       CASE WHEN octet_length(version_set_json)<=$4 THEN version_set_json END, octet_length(version_set_json),
       native_pin_origin_id IS NOT NULL
FROM trading_import_sessions WHERE id=$1 AND owner_member_id=$2 AND trading_book_id=$3 FOR UPDATE`,
		[]any{int64(id), int64(owner), int64(parent), pinport.MaxPinBytes},
		&scope.Status, &scope.Generation, &pending, &scope.Version, &scope.UpdatedAt, &activeRun,
		&scope.SourceTimezone, &scope.ReviewTimezone, &scope.DeclaredPositionMode, &scope.DataPolicyVersion,
		&versionText, &versionSize, &scope.HasNativeOrigin)
	if rowErr != nil && !errors.Is(rowErr, pgx.ErrNoRows) {
		return port.ValidationScope{}, safe(rowErr)
	}
	if err := s.deleted(ctx, owner, int64(id), "TRADING_IMPORT_SESSION"); err != nil {
		return port.ValidationScope{}, err
	}
	if errors.Is(rowErr, pgx.ErrNoRows) {
		return port.ValidationScope{}, importvalidate.ErrNotFound
	}
	if pending {
		return port.ValidationScope{}, importvalidate.ErrDeleted
	}
	if scope.Generation < 0 || scope.Version < 0 || scope.Version == math.MaxInt64 {
		return port.ValidationScope{}, importvalidate.ErrIntegrity
	}

	// A stored pin over the budget is a restore fault, not an absent pin.
	if versionText == nil && versionSize != nil {
		return port.ValidationScope{}, importvalidate.ErrIntegrity
	}
	if versionText != nil {
		scope.VersionSetJSON = *versionText
	}
	if activeRun != nil {
		scope.ActiveRunID = *activeRun
	}
	scope.UpdatedAt = scope.UpdatedAt.UTC()

	return scope, nil
}

func (s *Store) ClaimValidationKey(ctx context.Context, owner ident.OwnerID, key, fingerprint string) (port.ValidationClaim, error) {
	return s.claimRunKey(ctx, validateOperation, owner, key, fingerprint)
}

func (s *Store) claimRunKey(ctx context.Context, operation string, owner ident.OwnerID, key, fingerprint string) (port.ValidationClaim, error) {
	count, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_idempotency(owner_member_id,operation_id,request_key,payload_fingerprint)
VALUES($1,$4,$2,$3)
ON CONFLICT(owner_member_id,operation_id,request_key) DO NOTHING`, int64(owner), key, fingerprint, operation)
	if err != nil {
		return port.ValidationClaim{}, safe(err)
	}
	if count == 1 {
		return port.ValidationClaim{New: true}, nil
	}

	// A separate READ COMMITTED statement observes the winner after a unique-index wait.
	var claim port.ValidationClaim
	var resource *int64
	err = s.scope.Scan(ctx, s.pool, `
SELECT resource_id, payload_fingerprint FROM trading_idempotency
WHERE owner_member_id=$1 AND operation_id=$3 AND request_key=$2 FOR UPDATE`,
		[]any{int64(owner), key, operation}, &resource, &claim.Fingerprint)
	if errors.Is(err, pgx.ErrNoRows) {
		return port.ValidationClaim{}, importvalidate.ErrIntegrity
	}
	if err != nil {
		return port.ValidationClaim{}, safe(err)
	}
	if resource != nil {
		claim.SessionID = ident.SessionID(*resource)
	}

	return claim, nil
}

func (s *Store) CompleteValidationKey(ctx context.Context, owner ident.OwnerID, key string, id ident.SessionID) error {
	return s.completeRunKey(ctx, validateOperation, owner, key, id)
}

func (s *Store) completeRunKey(ctx context.Context, operation string, owner ident.OwnerID, key string, id ident.SessionID) error {
	count, err := s.scope.Exec(ctx, s.pool, `
UPDATE trading_idempotency SET resource_id=$3
WHERE owner_member_id=$1 AND operation_id=$4 AND request_key=$2 AND resource_id IS NULL`,
		int64(owner), key, int64(id), operation)
	if err != nil {
		return safe(err)
	}
	if count != 1 {
		return importvalidate.ErrIntegrity
	}

	return nil
}

// ActiveRunIsCurrent confirms the Session's active Run belongs to the same owner, Book and Session and is
// still in an active state.
func (s *Store) ActiveRunIsCurrent(ctx context.Context, scope port.ValidationScope) (bool, error) {
	if scope.ActiveRunID == "" {
		return false, nil
	}

	var current bool
	err := s.scope.Scan(ctx, s.pool, `
SELECT EXISTS (SELECT 1 FROM trading_normalization_runs
    WHERE id=$4::uuid AND import_session_id=$1 AND owner_member_id=$2 AND trading_book_id=$3
      AND status IN (`+activeRunStates+`))`,
		[]any{int64(scope.ID), int64(scope.Owner), int64(scope.BookID), scope.ActiveRunID}, &current)
	if err != nil {
		return false, safe(err)
	}

	return current, nil
}

// LoadValidationPins re-reads the pin and the three archives the Session was created under and verifies
// their bytes. The current configuration and the catalog are not consulted here.
func (s *Store) LoadValidationPins(ctx context.Context, scope port.ValidationScope) (port.ValidationPins, error) {
	if !scope.HasNativeOrigin || scope.VersionSetJSON == "" {
		return port.ValidationPins{}, importvalidate.ErrVersionUnavailable
	}

	var policy domain.Policy
	err := s.scope.Scan(ctx, s.pool, `
SELECT data_policy_version,retention_policy,masking_policy_version,evidence_retention,deletion_policy_version
FROM trading_import_sessions WHERE id=$1 AND owner_member_id=$2`,
		[]any{int64(scope.ID), int64(scope.Owner)},
		&policy.DataPolicyVersion, &policy.RetentionPolicy, &policy.MaskingPolicyVersion, &policy.EvidenceRetention, &policy.DeletionPolicyVersion)
	if err != nil {
		return port.ValidationPins{}, safe(err)
	}

	var origin pinport.NativeOrigin
	var manifest, evidence, terms []byte
	var manifestSize, evidenceSize, termsSize int64
	err = s.scope.Scan(ctx, s.pool, `
SELECT o.hash_rule_id,o.manifest_sha256,o.profile_id,o.approval_evidence_sha256,o.terms_snapshot_id,o.terms_sha256,
 CASE WHEN octet_length(m.content_bytes)<=$3 THEN m.content_bytes END,m.byte_count,
 CASE WHEN octet_length(e.content_bytes)<=$4 THEN e.content_bytes END,e.byte_count,
 CASE WHEN octet_length(t.content_bytes)<=$5 THEN t.content_bytes END,t.byte_count
FROM trading_import_pin_origins o
JOIN trading_import_pin_artifacts m ON m.content_sha256=o.manifest_sha256
JOIN trading_import_pin_artifacts e ON e.content_sha256=o.approval_evidence_sha256
JOIN trading_import_pin_artifacts t ON t.content_sha256=o.terms_sha256
WHERE o.session_id=$1 AND o.owner_member_id=$2`,
		[]any{int64(scope.ID), int64(scope.Owner), pinport.MaxManifestBytes, pinport.MaxEvidenceBytes, pinport.MaxTermsBytes},
		&origin.HashRule, &origin.ManifestSHA256, &origin.ProfileID, &origin.EvidenceSHA256, &origin.TermsID, &origin.TermsSHA256,
		&manifest, &manifestSize, &evidence, &evidenceSize, &terms, &termsSize)
	if errors.Is(err, pgx.ErrNoRows) {
		return port.ValidationPins{}, importvalidate.ErrIntegrity
	}
	if err != nil {
		return port.ValidationPins{}, safe(err)
	}
	if len(manifest) == 0 || len(evidence) == 0 || len(terms) == 0 ||
		manifestSize != int64(len(manifest)) || evidenceSize != int64(len(evidence)) || termsSize != int64(len(terms)) {
		return port.ValidationPins{}, importvalidate.ErrIntegrity
	}

	pins, err := importpins.DecodeNativeReceipt(policy, scope.VersionSetJSON, origin, string(manifest), string(evidence))
	if err != nil {
		return port.ValidationPins{}, pinReadFault(err)
	}
	instruments, err := importpins.DecodeStoredTerms(pins, origin, string(terms))
	if err != nil {
		return port.ValidationPins{}, pinReadFault(err)
	}

	return port.ValidationPins{
		Policy: pins.Policy(), Versions: pins.Versions(), VersionsJSON: pins.VersionsJSON(), Origin: origin, InstrumentsJSON: instruments,
	}, nil
}

// pinReadFault maps a stored pin that no supported producer wrote to an unavailable version. Bytes that
// fail their digest or binding are a restore fault.
func pinReadFault(err error) error {
	if errors.Is(err, pinport.ErrUnsupportedProfile) {
		return importvalidate.ErrVersionUnavailable
	}
	return importvalidate.ErrIntegrity
}

// maxValidationArtifacts bounds the locked set; a Session holds one artifact per role.
const maxValidationArtifacts = 16

func (s *Store) LockValidationArtifacts(ctx context.Context, scope port.ValidationScope) ([]port.ValidationArtifact, error) {
	var rows []port.ValidationArtifact
	err := s.scope.ReadRows(ctx, s.pool, `
SELECT id, artifact_role, content_type, byte_size, content_sha256, dialect_candidate, retention_status, raw_expires_at
FROM trading_source_artifacts WHERE import_session_id=$1 ORDER BY id LIMIT $2 FOR UPDATE`,
		[]any{int64(scope.ID), maxValidationArtifacts}, func(result pgx.Rows) error {
			for result.Next() {
				var row port.ValidationArtifact
				if err := result.Scan(&row.ID, &row.Role, &row.ContentType, &row.ByteSize, &row.SHA256,
					&row.DialectCandidate, &row.Retention, &row.RawExpiresAt); err != nil {
					return err
				}
				row.RawExpiresAt = row.RawExpiresAt.UTC()
				rows = append(rows, row)
			}
			return nil
		})
	if err != nil {
		return nil, safe(err)
	}
	if len(rows) == maxValidationArtifacts {
		return nil, importvalidate.ErrIntegrity
	}

	return rows, nil
}

// InsertAdmission stores the first Run of a received Session.
func (s *Store) InsertAdmission(ctx context.Context, scope port.ValidationScope, a normalizationrun.Admission) error {
	return s.insertRun(ctx, scope, a, domain.Received, "VALIDATION_ADMITTED")
}

// insertRun stores the Run, its first attempt, its Dispatch, the transition of the Session from the given status to
// VALIDATING and the audit event. Any failure rolls the transaction back, including the key claim taken earlier.
func (s *Store) insertRun(ctx context.Context, scope port.ValidationScope, a normalizationrun.Admission, from domain.Status, event string) error {
	var active bool
	if err := s.scope.Scan(ctx, s.pool, `
SELECT EXISTS (SELECT 1 FROM trading_normalization_runs WHERE import_session_id=$1 AND status IN (`+activeRunStates+`))`,
		[]any{int64(scope.ID)}, &active); err != nil {
		return safe(err)
	}
	if active {
		return importvalidate.ErrStateConflict
	}

	count, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_normalization_runs
(id, retry_of_run_id, import_session_id, trading_book_id, owner_member_id, input_fingerprint, logical_key,
 input_json, input_identity_json, target_version_set_json, instrument_terms_json, data_policy_version,
 retry_policy_version, retry_policy_json, result_delivery_policy_json,
 deletion_generation, status, current_attempt, attempt_token, compute_job_id,
 last_failure_code, next_attempt_at, created_at, started_at, updated_at, completed_at, version,
 result_schema_version, result_hash_specification_version)
VALUES ($1::uuid,NULLIF($20,'')::uuid,$2,$3,$4,$5,$6,$7::jsonb,$8::jsonb,$9::jsonb,$10::jsonb,$11,$12,$13::jsonb,$14::jsonb,
 $15,'DISPATCH_PENDING',1,$16::uuid,NULL,NULL,$17,$17,NULL,$17,NULL,0,$18,$19)`,
		a.RunID, int64(scope.ID), int64(scope.BookID), int64(scope.Owner), a.InputFingerprint, a.LogicalKey,
		a.InputJSON, a.InputIdentityJSON, a.TargetVersionSetJSON, a.InstrumentTermsJSON, a.DataPolicyVersion,
		a.RetryPolicyVersion, a.RetryPolicyJSON, a.DeliveryPolicyJSON,
		a.Generation, a.AttemptToken, a.CreatedAt, a.ResultPin.SchemaVersion, a.ResultPin.HashSpecificationVersion,
		a.RetryOfRunID)
	if err != nil {
		return safe(err)
	}
	if count != 1 {
		return importvalidate.ErrIntegrity
	}

	count, err = s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_normalization_attempts(run_id,attempt_number,attempt_token,started_at) VALUES ($1::uuid,1,$2::uuid,$3)`,
		a.RunID, a.AttemptToken, a.CreatedAt)
	if err != nil {
		return safe(err)
	}
	if count != 1 {
		return importvalidate.ErrIntegrity
	}

	count, err = s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_normalization_dispatches
(id,run_id,compute_key,status,attempt_count,next_attempt_at,lease_owner,lease_expires_at,last_failure_code,
 created_at,updated_at,result_schema_version,result_hash_specification_version)
VALUES ($1::uuid,$2::uuid,$3,'PENDING',0,$4,NULL,NULL,NULL,$4,$4,$5,$6)`,
		a.DispatchID, a.RunID, a.ComputeKey, a.CreatedAt, a.ResultPin.SchemaVersion, a.ResultPin.HashSpecificationVersion)
	if err != nil {
		return safe(err)
	}
	if count != 1 {
		return importvalidate.ErrIntegrity
	}

	count, err = s.scope.Exec(ctx, s.pool, `
UPDATE trading_import_sessions SET status='VALIDATING', active_normalization_run_id=$6::uuid,
    validation_started_at=$7, updated_at=$7,
    failure_code=NULL, failure_retryable=NULL, failure_user_action=NULL, failure_occurred_at=NULL, version=version+1
WHERE id=$1 AND owner_member_id=$2 AND trading_book_id=$3 AND version=$4 AND deletion_generation=$5
  AND status=$8 AND NOT deletion_pending`,
		int64(scope.ID), int64(scope.Owner), int64(scope.BookID), scope.Version, scope.Generation, a.RunID, a.CreatedAt, string(from))
	if err != nil {
		return safe(err)
	}
	if count != 1 {
		return importvalidate.ErrConcurrent
	}

	count, err = s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_normalization_audit(run_id,event,safe_failure_code,occurred_at) VALUES ($1::uuid,$3,NULL,$2)`,
		a.RunID, a.CreatedAt, event)
	if err != nil {
		return safe(err)
	}
	if count != 1 {
		return importvalidate.ErrIntegrity
	}

	return nil
}

// ValidationView reads the Session through the same statement-snapshot projection the GET uses, inside this
// transaction, so an admitted Session is never reported as missing.
func (s *Store) ValidationView(ctx context.Context, scope port.ValidationScope, now time.Time) (importsession.SessionView, error) {
	return NewSessionReader(s.pool, s.scope).GetForBook(ctx, int64(scope.Owner), int64(scope.BookID), int64(scope.ID), now)
}
