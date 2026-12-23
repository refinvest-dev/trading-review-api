package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/port"
)

// PublicationOpen takes the shared transition lock and reads the pause flag in a second statement, so a pause
// that committed while this transaction waited is observed.
func (s *DispatchStore) PublicationOpen(ctx context.Context) (bool, error) {
	if _, err := s.scope.Exec(ctx, s.pool,
		`SELECT pg_advisory_xact_lock_shared(hashtext(current_schema()), 28028)`); err != nil {
		return false, err
	}
	var paused bool
	err := s.scope.Scan(ctx, s.pool, `SELECT paused FROM trading_normalization_transition WHERE singleton`,
		nil, &paused)
	return err == nil && !paused, err
}

func (s *DispatchStore) LockPublicationScope(ctx context.Context, c port.ClaimedDispatch) (bool, error) {
	return s.lockScope(ctx, c, "FOR UPDATE")
}

func (s *DispatchStore) LockRaw(ctx context.Context, c port.ClaimedDispatch,
	artifacts []normalizationrun.ArtifactInput, now time.Time,
) (bool, error) {
	for _, a := range artifacts {
		var available bool
		err := s.scope.Scan(ctx, s.pool, `
SELECT retention_status='ACTIVE' AND deleted_at IS NULL AND object_key IS NOT NULL AND wrapped_dek IS NOT NULL
  AND key_version IS NOT NULL AND raw_expires_at>$5
FROM trading_source_artifacts WHERE id=$1 AND import_session_id=$2 AND content_sha256=$3 AND byte_size=$4
FOR UPDATE`, []any{a.ID, c.SessionID, a.SHA256, a.ContentLength, now}, &available)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil || !available {
			return false, err
		}
	}
	return true, nil
}

func (s *DispatchStore) HoldPublication(ctx context.Context, c port.ClaimedDispatch, code string,
	next, now time.Time,
) (bool, error) {
	changed, err := s.changeDispatch(ctx, c, now, `next_attempt_at=$4,last_failure_code=$5`, next, code)
	if err != nil || !changed {
		return false, err
	}
	return true, s.exactlyOne(ctx, `UPDATE trading_normalization_result_staging
SET state='VALIDATED',validated_at=COALESCE(validated_at,$2),updated_at=$2
WHERE run_id=$1::uuid AND state IN ('RECEIVING','VALIDATED')`, c.RunID, now)
}

// stagedArray is the collection of one section in its canonical order. $2 is the Run.
func stagedArray(section string) string {
	return `COALESCE((SELECT jsonb_agg(item_json ORDER BY item_sort_key COLLATE "C")
  FROM trading_normalization_staged_items WHERE run_id=$2::uuid AND section_type='` + section + `'),'[]'::jsonb)`
}

// stagedSingleton is the only row of one section. $2 is the Run.
func stagedSingleton(section string) string {
	return `(SELECT item_json FROM trading_normalization_staged_items
  WHERE run_id=$2::uuid AND section_type='` + section + `')`
}

// The large collections are assembled inside PostgreSQL and never pass through the process.
var insertRevision = `
INSERT INTO trading_ledger_revisions
 (id,run_id,trading_book_id,import_session_id,revision_number,input_set_hash,input_hash_specification_version,
  input_identity_json,target_version_set_json,result_schema_version,result_hash_specification_version,result_hash,
  ledger_content_hash,reconciliation_manifest_hash,reconciliation_manifest_json,coverage_json,capability_json,
  quality_report_json,counts_json,section_digests_json,published_at)
SELECT $1::uuid,$2::uuid,$3::bigint,$4::bigint,
  (SELECT COALESCE(max(revision_number),0)+1 FROM trading_ledger_revisions WHERE trading_book_id=$3::bigint),
  r.input_fingerprint,r.input_identity_json->>'hashSpecificationVersion',r.input_identity_json,
  r.input_identity_json->'targetVersionSet',$5,$6,$7,$8,$9,
  ` + stagedSingleton(domain.ReconciliationManifest) + ` || jsonb_build_object(
    'reviewUnits',` + stagedArray(domain.ReviewUnits) + `,
    'reconciliationMatches',` + stagedArray(domain.ReconciliationMatches) + `,
    'reconciliationIssues',` + stagedArray(domain.ReconciliationIssues) + `,
    'artifactCoverages',` + stagedArray(domain.ArtifactCoverages) + `,
    'capability',` + stagedArray(domain.Capabilities) + `),
  ` + stagedArray(domain.ArtifactCoverages) + `,
  ` + stagedArray(domain.Capabilities) + `,
  ` + stagedSingleton(domain.QualityReport) + ` || jsonb_build_object(
    'validationIssues',` + stagedArray(domain.ValidationIssues) + `),
  $10::jsonb,$11::jsonb,$12
FROM trading_normalization_runs r WHERE r.id=$2::uuid`

// A record row belongs to one source evidence, so Sessions that hold the same trade keep their own rows (ADR-101).
// The same record ID under other evidence is another row; the same row with other content is a conflict.
// $1 is the Book, $2 the Session, $3 the Run and $4 the evidence schema version.
const (
	insertEvidence = `
INSERT INTO trading_source_evidence_snapshots
 (trading_book_id,import_session_id,snapshot_id,source_artifact_id,source_row_number,evidence_schema_version,
  masking_policy_version,evidence_json)
SELECT $1,$2,item_identity,(item_json->>'coreArtifactId')::bigint,(item_json->>'sourceRowNumber')::bigint,$4,
  item_json->>'maskingPolicyVersion',item_json
FROM trading_normalization_staged_items WHERE run_id=$3::uuid AND section_type='SOURCE_EVIDENCE_SNAPSHOTS'
ON CONFLICT DO NOTHING`
	evidenceConflict = `
SELECT EXISTS (SELECT 1 FROM trading_normalization_staged_items i
LEFT JOIN trading_source_evidence_snapshots e ON e.trading_book_id=$1 AND e.snapshot_id=i.item_identity
WHERE i.run_id=$2::uuid AND i.section_type='SOURCE_EVIDENCE_SNAPSHOTS'
  AND (e.snapshot_id IS NULL OR e.evidence_json<>i.item_json))`
	insertRecords = `
INSERT INTO trading_records (trading_book_id,record_id,source_evidence_snapshot_id,record_hash,record_json)
SELECT $1,item_identity,item_json->>'sourceEvidenceSnapshotId',item_json->>'recordHash',item_json
FROM trading_normalization_staged_items WHERE run_id=$2::uuid AND section_type='CANONICAL_RECORDS'
ON CONFLICT DO NOTHING`
	recordConflict = `
SELECT EXISTS (SELECT 1 FROM trading_normalization_staged_items i
LEFT JOIN trading_records r ON r.trading_book_id=$1 AND r.record_id=i.item_identity
  AND r.source_evidence_snapshot_id=i.item_json->>'sourceEvidenceSnapshotId'
WHERE i.run_id=$2::uuid AND i.section_type='CANONICAL_RECORDS'
  AND (r.record_id IS NULL OR r.record_json<>i.item_json))`
)

// The members of the new Revision. Records take the Book, the rest only $1 the Revision and $2 the Run.
const insertRevisionRecords = `
INSERT INTO trading_ledger_revision_records
 (revision_id,trading_book_id,record_id,source_evidence_snapshot_id,semantic_order_key)
SELECT $1::uuid,$2::bigint,item_identity,item_json->>'sourceEvidenceSnapshotId',item_identity
FROM trading_normalization_staged_items
WHERE run_id=$3::uuid AND section_type='CANONICAL_RECORDS'`

var insertReviewUnits = []string{
	`INSERT INTO trading_ledger_review_units (revision_id,review_unit_id,unit_json)
SELECT $1::uuid,item_identity,item_json FROM trading_normalization_staged_items
WHERE run_id=$2::uuid AND section_type='REVIEW_UNITS'`,
	`INSERT INTO trading_ledger_allocations (revision_id,allocation_id,review_unit_id,record_id,allocation_json)
SELECT $1::uuid,a.value->>'allocationId',u.item_identity,a.value->>'recordId',a.value
FROM trading_normalization_staged_items u CROSS JOIN LATERAL jsonb_array_elements(u.item_json->'allocations') a(value)
WHERE u.run_id=$2::uuid AND u.section_type='REVIEW_UNITS'`,
}

func (s *DispatchStore) Publish(ctx context.Context, p port.Publication, now time.Time) error {
	c, header := p.Claim, p.Header
	counts, err := json.Marshal(p.Verified.Counts)
	if err != nil {
		return err
	}
	digests, err := json.Marshal(p.Verified.SectionDigests)
	if err != nil {
		return err
	}
	var revision, evidenceSchema string
	if err := s.scope.Scan(ctx, s.pool, `
SELECT gen_random_uuid()::text,
  input_identity_json#>>'{targetVersionSet,reconstruction,evidenceSchemaVersion}'
FROM trading_normalization_runs WHERE id=$1::uuid`, []any{c.RunID}, &revision, &evidenceSchema); err != nil {
		return err
	}

	if err := s.exactlyOne(ctx, insertRevision, revision, c.RunID, c.BookID, c.SessionID, c.RunPin.SchemaVersion,
		c.RunPin.HashSpecificationVersion, p.Verified.ResultHash, p.Verified.LedgerContentHash, p.Verified.ManifestHash,
		string(counts), string(digests), now); err != nil {
		return err
	}
	if _, err := s.scope.Exec(ctx, s.pool, insertEvidence, c.BookID, c.SessionID, c.RunID, evidenceSchema); err != nil {
		return err
	}
	if err := s.refuseConflict(ctx, evidenceConflict, c.BookID, c.RunID); err != nil {
		return err
	}
	if _, err := s.scope.Exec(ctx, s.pool, insertRecords, c.BookID, c.RunID); err != nil {
		return err
	}
	if err := s.refuseConflict(ctx, recordConflict, c.BookID, c.RunID); err != nil {
		return err
	}
	if _, err := s.scope.Exec(ctx, s.pool, insertRevisionRecords, revision, c.BookID, c.RunID); err != nil {
		return err
	}
	for _, insert := range insertReviewUnits {
		if _, err := s.scope.Exec(ctx, s.pool, insert, revision, c.RunID); err != nil {
			return err
		}
	}
	if c.RunPin == normalizationrun.ResultPinV2 {
		if err := s.publishSupplement(ctx, revision, c.RunID); err != nil {
			return err
		}
	}
	if err := s.accept(ctx, p, revision, now); err != nil {
		return err
	}
	if err := s.enqueueAcknowledgement(ctx, c, header, domain.Persisted, 0, now); err != nil {
		return err
	}
	if err := s.audit(ctx, c.RunID, "LEDGER_PUBLISHED", nil, now); err != nil {
		return err
	}
	return s.DiscardStage(ctx, c.RunID)
}

func (s *DispatchStore) refuseConflict(ctx context.Context, query string, book int64, run string) error {
	var conflicting bool
	if err := s.scope.Scan(ctx, s.pool, query, []any{book, run}, &conflicting); err != nil {
		return err
	}
	if conflicting {
		return domain.ResultError{Code: domain.ItemConflict}
	}
	return nil
}

// accept moves the Session, its raw files, the Book pointer, the Run and the dispatch to their published state.
func (s *DispatchStore) accept(ctx context.Context, p port.Publication, revision string, now time.Time) error {
	c := p.Claim
	if err := s.exactlyOne(ctx, `UPDATE trading_import_sessions SET status='ACCEPTED',
created_ledger_revision_id=$2::uuid,failure_code=NULL,failure_retryable=NULL,failure_user_action=NULL,
failure_occurred_at=NULL,accepted_at=$3,updated_at=GREATEST(updated_at,$3),version=version+1
WHERE id=$1 AND status='VALIDATING' AND active_normalization_run_id=$4::uuid AND deletion_generation=$5
  AND NOT deletion_pending AND retention_policy='TRADING_RETENTION_V1'`,
		c.SessionID, revision, now, c.RunID, c.Generation); err != nil {
		return err
	}
	for _, artifact := range p.Artifacts {
		if err := s.exactlyOne(ctx, `UPDATE trading_source_artifacts SET raw_expires_at=$3,version=version+1
WHERE id=$1 AND import_session_id=$2 AND retention_status='ACTIVE'`,
			artifact.ID, c.SessionID, now.Add(domain.AcceptedRawRetention)); err != nil {
			return err
		}
	}
	if err := s.exactlyOne(ctx, `UPDATE trading_books SET latest_ledger_revision_id=$2::uuid,
updated_at=GREATEST(updated_at,$3),version=version+1 WHERE id=$1 AND status='ACTIVE'`,
		c.BookID, revision, now); err != nil {
		return err
	}
	if err := s.exactlyOne(ctx, `UPDATE trading_normalization_runs SET status='PUBLISHED',completed_at=$2,
updated_at=$2,version=version+1 WHERE id=$1::uuid AND status='RESULT_READY'`, c.RunID, now); err != nil {
		return err
	}
	if _, err := s.scope.Exec(ctx, s.pool, `UPDATE trading_normalization_attempts
SET completed_at=$3,result_category='PUBLISHED' WHERE run_id=$1::uuid AND attempt_token=$2::uuid
  AND completed_at IS NULL`, c.RunID, c.AttemptToken, now); err != nil {
		return err
	}
	changed, err := s.changeDispatch(ctx, c.ClaimedDispatch, now, `status='PUBLISHED',last_failure_code=NULL`)
	if err == nil && !changed {
		err = errStateChanged
	}
	return err
}

func (s *DispatchStore) enqueueAcknowledgement(ctx context.Context, c port.ClaimedResult,
	h port.StageHeader, disposition string, generation int64, now time.Time,
) error {
	var current any
	if disposition == domain.DiscardedStale {
		current = generation
	}
	_, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_normalization_ack_dispatches
 (id,run_id,core_import_session_id,compute_job_id,payload_id,payload_sha256,result_hash,attempt_token,
  deletion_generation,current_deletion_generation,disposition,idempotency_key,retry_policy_json,
  payload_expires_at,status,next_attempt_at,created_at,updated_at)
VALUES (gen_random_uuid(),$1::uuid,$2,$3,$4,$5,$6,$7::uuid,$8,$9,$10,$11,$12::jsonb,$13,'PENDING',$14,$14,$14)
ON CONFLICT (idempotency_key) DO NOTHING`,
		c.RunID, c.SessionID, h.JobID, h.PayloadID, h.TransportSHA256, h.ResultHash, h.AttemptToken,
		h.DeletionGeneration, current, disposition,
		domain.AcknowledgementKey(c.RunID, h.JobID, h.PayloadID, disposition), c.RetryPolicyJSON, h.ExpiresAt, now)
	return err
}

func (s *DispatchStore) StaleGeneration(ctx context.Context, c port.ClaimedDispatch) (int64, error) {
	var generation int64
	err := s.scope.Scan(ctx, s.pool, `
SELECT GREATEST(s.deletion_generation,
  CASE WHEN b.status='DELETION_PENDING' THEN b.deletion_generation ELSE 0 END,
  CASE WHEN a.status='DELETION_PENDING' THEN a.deletion_generation ELSE 0 END)
FROM trading_import_sessions s JOIN trading_books b ON b.id=s.trading_book_id
JOIN trading_accounts a ON a.id=b.account_id WHERE s.id=$1 AND s.owner_member_id=$2`,
		[]any{c.SessionID, c.OwnerID}, &generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return generation, err
}

func (s *DispatchStore) DiscardStale(ctx context.Context, c port.ClaimedResult, h port.StageHeader,
	generation int64, now time.Time,
) (bool, error) {
	changed, err := s.finish(ctx, c.ClaimedDispatch, "OBSOLETE", nil, now)
	if err != nil || !changed {
		return false, err
	}
	if err := s.enqueueAcknowledgement(ctx, c, h, domain.DiscardedStale, generation, now); err != nil {
		return false, err
	}
	if err := s.DiscardStage(ctx, c.RunID); err != nil {
		return false, err
	}
	return true, s.audit(ctx, c.RunID, "STALE_RESULT_DISCARDED", nil, now)
}
