package normalization

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

var (
	_ persistence.ResultQueue = (*Results)(nil)
	_ persistence.StageReader = (*Results)(nil)
	_ persistence.ResultStore = (*DispatchStore)(nil)
)

var receiving = stage{dispatch: "RESULT_READY", runs: `'RESULT_READY'`}

const stagePage = 200

// Results claims completed dispatches and reads stages on the pool.
type Results struct{ pool *pgxpool.Pool }

func NewResults(pool *pgxpool.Pool) *Results { return &Results{pool: pool} }

// NewResultStore binds the store of a claimed RESULT_READY dispatch to one transaction.
func NewResultStore(pool *pgxpool.Pool, scope *database.Scope) *DispatchStore {
	return &DispatchStore{pool: pool, scope: scope, stage: receiving}
}

// ClaimResultReady leaves results of another result pair to a Worker that supports them.
func (r *Results) ClaimResultReady(ctx context.Context, owner string, now, until time.Time) (
	persistence.ClaimedResult, bool, error,
) {
	schemas, hashSpecifications := supportedPinColumns()
	var c persistence.ClaimedResult
	err := r.pool.QueryRow(ctx, `
WITH due AS (
  SELECT d.id FROM trading_normalization_dispatches d
  JOIN trading_normalization_runs r ON r.id=d.run_id
  LEFT JOIN trading_normalization_result_staging s ON s.run_id=d.run_id
  WHERE d.status='RESULT_READY' AND d.next_attempt_at<=$1 AND (d.lease_expires_at IS NULL OR d.lease_expires_at<=$1)
    AND (r.result_schema_version,r.result_hash_specification_version) IN (SELECT * FROM unnest($4::text[],$5::text[]))
    AND (COALESCE(s.state,'')<>'VALIDATED'
      OR NOT EXISTS (SELECT 1 FROM trading_normalization_transition WHERE singleton AND paused))
  ORDER BY d.next_attempt_at,d.id LIMIT 1 FOR UPDATE OF d SKIP LOCKED)
UPDATE trading_normalization_dispatches d
SET lease_owner=$2::uuid,lease_expires_at=$3,result_attempt_count=d.result_attempt_count+1,updated_at=$1
FROM due, trading_normalization_runs r
WHERE d.id=due.id AND r.id=d.run_id
RETURNING d.id::text,d.compute_key,d.result_attempt_count,d.result_schema_version,d.result_hash_specification_version,
  r.result_schema_version,r.result_hash_specification_version,r.id::text,r.attempt_token::text,
  r.owner_member_id,r.trading_book_id,r.import_session_id,r.deletion_generation,r.input_fingerprint,
  r.input_json::text,COALESCE(r.input_identity_json::text,''),r.instrument_terms_json::text,
  COALESCE(r.result_delivery_policy_json::text,''),r.retry_policy_json::text,r.created_at,
  COALESCE(r.compute_job_id,''),COALESCE(d.last_failure_code,'')`,
		now, owner, until, schemas, hashSpecifications,
	).Scan(&c.DispatchID, &c.ComputeKey, &c.AttemptCount, &c.DispatchPin.SchemaVersion, &c.DispatchPin.HashSpecificationVersion,
		&c.RunPin.SchemaVersion, &c.RunPin.HashSpecificationVersion, &c.RunID, &c.AttemptToken,
		&c.OwnerID, &c.BookID, &c.SessionID, &c.Generation, &c.InputFingerprint,
		&c.InputJSON, &c.IdentityJSON, &c.InstrumentTermsJSON,
		&c.DeliveryPolicyJSON, &c.RetryPolicyJSON, &c.RunCreatedAt,
		&c.JobID, &c.LastFailureCode)
	if errors.Is(err, pgx.ErrNoRows) {
		return persistence.ClaimedResult{}, false, nil
	}
	if err != nil {
		return persistence.ClaimedResult{}, false, err
	}
	c.LeaseOwner = owner
	return c, true, nil
}

// Load ignores a stage written in another format; BeginStage replaces it.
func (r *Results) Load(ctx context.Context, runID string) (persistence.Stored, bool, error) {
	var s persistence.Stored
	var counts, digests string
	err := r.pool.QueryRow(ctx, `
SELECT payload_id,compute_job_id,attempt_token::text,deletion_generation,byte_size,transport_sha256,result_hash,
  manifest_hash,payload_expires_at,COALESCE(result_delivery_policy_version,''),COALESCE(content_encoding,''),
  result_schema_version,result_hash_specification_version,counts_json::text,section_digests_json::text,
  CASE WHEN base_json->>'`+domain.StageFormatField+`'=$2 THEN base_json::text ELSE '' END
FROM trading_normalization_result_staging WHERE run_id=$1::uuid`, runID, domain.StageFormat,
	).Scan(&s.Header.PayloadID, &s.Header.JobID, &s.Header.AttemptToken, &s.Header.DeletionGeneration,
		&s.Header.ByteSize, &s.Header.TransportSHA256, &s.Header.ResultHash, &s.Header.ManifestHash,
		&s.Header.ExpiresAt, &s.Header.DeliveryPolicyVersion, &s.Header.ContentEncoding,
		&s.Header.ResultSchemaVersion, &s.Header.ResultHashSpecification, &counts, &digests, &s.Base)
	if errors.Is(err, pgx.ErrNoRows) {
		return persistence.Stored{}, false, nil
	}
	if err != nil {
		return persistence.Stored{}, false, err
	}
	s.Header.Counts, s.Header.SectionDigests = json.RawMessage(counts), json.RawMessage(digests)
	return s, true, nil
}

func (r *Results) Stage(ctx context.Context, runID string) domain.Stage {
	return storedStage{ctx: ctx, pool: r.pool, run: runID}
}

type storedStage struct {
	ctx  context.Context
	pool *pgxpool.Pool
	run  string
}

// Counts includes the rows nested inside review units and the quality report, as Core counts them.
func (s storedStage) Counts() (map[string]int64, error) {
	rows, err := s.pool.Query(s.ctx, `
SELECT section_type,count(*) FROM trading_normalization_staged_items WHERE run_id=$1::uuid GROUP BY section_type
UNION ALL
SELECT '`+domain.PositionAllocations+`',COALESCE(sum(jsonb_array_length(item_json->'allocations')),0)::bigint
FROM trading_normalization_staged_items WHERE run_id=$1::uuid AND section_type='`+domain.ReviewUnits+`'
UNION ALL
SELECT '`+domain.ExcludedReviewUnits+`',count(*) FILTER (WHERE jsonb_array_length(item_json->'exclusionReasons')>0)
FROM trading_normalization_staged_items WHERE run_id=$1::uuid AND section_type='`+domain.ReviewUnits+`'`, s.run)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int64{}
	for rows.Next() {
		var section string
		var count int64
		if err := rows.Scan(&section, &count); err != nil {
			return nil, err
		}
		counts[section] += count
	}
	return counts, rows.Err()
}

// Visit reads one page at a time and holds no connection while accept runs.
func (s storedStage) Visit(section string, accept func(domain.StagedItem) error) error {
	after := ""
	for {
		page, last, err := s.page(section, after)
		if err != nil {
			return err
		}
		for _, item := range page {
			if err := accept(item); err != nil {
				return err
			}
		}
		if len(page) < stagePage {
			return nil
		}
		after = last
	}
}

func (s storedStage) page(section, after string) ([]domain.StagedItem, string, error) {
	rows, err := s.pool.Query(s.ctx, `
SELECT item_identity,item_sha256,item_json::text,item_sort_key FROM trading_normalization_staged_items
WHERE run_id=$1::uuid AND section_type=$2 AND item_sort_key IS NOT NULL AND item_sort_key COLLATE "C">$3 COLLATE "C"
ORDER BY item_sort_key COLLATE "C" LIMIT $4`, s.run, section, after, stagePage)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var page []domain.StagedItem
	last := ""
	for rows.Next() {
		item := domain.StagedItem{Section: section}
		if err := rows.Scan(&item.Identity, &item.ContentHash, &item.JSON, &last); err != nil {
			return nil, "", err
		}
		page = append(page, item)
	}
	return page, last, rows.Err()
}

// The reference checks Core runs over a stage. $1 is the run; a true row means a broken reference.
var referenceChecks = []string{
	// Records point at a snapshot and carry a record hash. EXCEPT also keeps a record that names no snapshot.
	`SELECT 1 FROM trading_normalization_staged_items
WHERE run_id=$1::uuid AND section_type='CANONICAL_RECORDS' AND (item_json->>'recordHash') !~ '^[0-9a-f]{64}$'
UNION ALL
SELECT 1 FROM (
  SELECT item_json->>'sourceEvidenceSnapshotId' FROM trading_normalization_staged_items
  WHERE run_id=$1::uuid AND section_type='CANONICAL_RECORDS'
  EXCEPT
  SELECT item_identity FROM trading_normalization_staged_items
  WHERE run_id=$1::uuid AND section_type='SOURCE_EVIDENCE_SNAPSHOTS') unknown`,
	// Allocations name their unit and an existing record. EXCEPT also keeps an allocation that names no record.
	`SELECT 1 FROM trading_normalization_staged_items u
CROSS JOIN LATERAL jsonb_array_elements(u.item_json->'allocations') a(value)
WHERE u.run_id=$1::uuid AND u.section_type='REVIEW_UNITS'
  AND (a.value->>'reviewUnitId' IS DISTINCT FROM u.item_identity OR NULLIF(a.value->>'allocationId','') IS NULL)
UNION ALL
SELECT 1 FROM (
  SELECT a.value->>'recordId' FROM trading_normalization_staged_items u
  CROSS JOIN LATERAL jsonb_array_elements(u.item_json->'allocations') a(value)
  WHERE u.run_id=$1::uuid AND u.section_type='REVIEW_UNITS'
  EXCEPT
  SELECT item_identity FROM trading_normalization_staged_items
  WHERE run_id=$1::uuid AND section_type='CANONICAL_RECORDS') unknown`,
	`SELECT 1 FROM (
  SELECT a.value->>'allocationId' FROM trading_normalization_staged_items u
  CROSS JOIN LATERAL jsonb_array_elements(u.item_json->'allocations') a(value)
  WHERE u.run_id=$1::uuid AND u.section_type='REVIEW_UNITS'
  GROUP BY 1 HAVING count(*)>1) duplicate`,
	// A match names a summary record, and the records and units it lists are of this result. EXCEPT also keeps a
	// match that names no summary.
	`WITH matched AS (
  SELECT item_json AS item FROM trading_normalization_staged_items m
  WHERE m.run_id=$1::uuid AND m.section_type='RECONCILIATION_MATCHES')
SELECT 1 FROM (
  (SELECT item->>'summaryRecordId' FROM matched
    UNION ALL
    SELECT e.id FROM matched CROSS JOIN LATERAL jsonb_array_elements_text(item->'evidenceRecordIds') e(id))
  EXCEPT
  SELECT item_identity FROM trading_normalization_staged_items
  WHERE run_id=$1::uuid AND section_type='CANONICAL_RECORDS') unknown_record
UNION ALL
SELECT 1 FROM (
  (SELECT item->>'reviewUnitId' FROM matched WHERE item->>'reviewUnitId' IS NOT NULL
    UNION ALL
    SELECT c.id FROM matched CROSS JOIN LATERAL jsonb_array_elements_text(item->'candidateReviewUnitIds') c(id))
  EXCEPT
  SELECT item_identity FROM trading_normalization_staged_items
  WHERE run_id=$1::uuid AND section_type='REVIEW_UNITS') unknown_unit`,
	`SELECT 1 FROM trading_normalization_staged_items i
WHERE i.run_id=$1::uuid AND i.section_type='RECONCILIATION_ISSUES' AND (
  (i.item_json->>'reviewUnitId' IS NOT NULL AND NOT EXISTS (SELECT 1 FROM trading_normalization_staged_items u
    WHERE u.run_id=i.run_id AND u.section_type='REVIEW_UNITS' AND u.item_identity=i.item_json->>'reviewUnitId'))
  OR (i.item_json->>'summaryRecordId' IS NOT NULL AND NOT EXISTS (SELECT 1 FROM trading_normalization_staged_items r
    WHERE r.run_id=i.run_id AND r.section_type='CANONICAL_RECORDS' AND r.item_identity=i.item_json->>'summaryRecordId'))
  OR EXISTS (SELECT 1 FROM jsonb_array_elements_text(i.item_json->'evidenceRecordIds') e(id)
    WHERE NOT EXISTS (SELECT 1 FROM trading_normalization_staged_items r WHERE r.run_id=i.run_id
      AND r.section_type='CANONICAL_RECORDS' AND r.item_identity=e.id)))`,
}

var _ domain.SupplementStage = storedStage{}

// CheckSupplementReferences compares the staged supplement with the other sections, as Core and Compute do, and
// adds the comparison of the PnL currency with the settlement asset the Run pinned.
func (s storedStage) CheckSupplementReferences() error {
	for _, check := range supplementChecks {
		var broken bool
		if err := s.pool.QueryRow(s.ctx, `SELECT EXISTS (`+check.query+`)`, s.run).Scan(&broken); err != nil {
			return err
		}
		if broken {
			return domain.ResultError{Code: check.code}
		}
	}
	return nil
}

func (r *Results) InvalidEvidence(ctx context.Context, runID string, artifacts []domain.ArtifactInput) (bool, error) {
	ids := map[string]string{}
	for _, artifact := range artifacts {
		ids[artifact.Role] = strconv.FormatInt(artifact.ID, 10)
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return false, err
	}

	var invalid bool
	// Each snapshot names the pinned artifact of its role and one source row.
	err = r.pool.QueryRow(ctx, `SELECT EXISTS (
SELECT 1 FROM trading_normalization_staged_items e
WHERE e.run_id=$1::uuid AND e.section_type='SOURCE_EVIDENCE_SNAPSHOTS'
  AND (($2::jsonb ->> (e.item_json->>'artifactRole')) IS DISTINCT FROM e.item_json->>'coreArtifactId'
    OR COALESCE(e.item_json->>'sourceRowNumber','') !~ '^[1-9][0-9]*$'
    OR COALESCE(e.item_json->>'sourceRowHash','') !~ '^[0-9a-f]{64}$'))`, runID, string(raw)).Scan(&invalid)
	for _, check := range referenceChecks {
		if err != nil || invalid {
			break
		}
		err = r.pool.QueryRow(ctx, `SELECT EXISTS (`+check+`)`, runID).Scan(&invalid)
	}
	return invalid, err
}

func (s *DispatchStore) HoldLease(ctx context.Context, c persistence.ClaimedDispatch, now time.Time) (bool, error) {
	var held bool
	err := s.scope.Scan(ctx, s.pool, `
SELECT status='RESULT_READY' AND lease_owner=$2::uuid AND lease_expires_at>$3
FROM trading_normalization_dispatches WHERE id=$1::uuid FOR UPDATE`,
		[]any{c.DispatchID, c.LeaseOwner, now}, &held)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return held, err
}

func (s *DispatchStore) BeginStage(ctx context.Context, runID string, h persistence.StageHeader, now time.Time) error {
	// A stage of an older format did not keep its rows and is rebuilt.
	if _, err := s.scope.Exec(ctx, s.pool, `DELETE FROM trading_normalization_result_staging
WHERE run_id=$1::uuid AND base_json IS NOT NULL AND base_json->>'`+domain.StageFormatField+`' IS DISTINCT FROM $2`,
		runID, domain.StageFormat); err != nil {
		return err
	}
	if _, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_normalization_result_staging
 (run_id,payload_id,compute_job_id,attempt_token,deletion_generation,transport_sha256,byte_size,payload_expires_at,
  result_delivery_policy_version,content_encoding,result_hash,result_schema_version,
  result_hash_specification_version,state,counts_json,section_digests_json,manifest_hash,created_at,updated_at)
VALUES ($1::uuid,$2,$3,$4::uuid,$5,$6,$7,$8,$9,$10,$11,$12,$13,'RECEIVING',$14::jsonb,$15::jsonb,$16,$17,$17)
ON CONFLICT (run_id) DO NOTHING`,
		runID, h.PayloadID, h.JobID, h.AttemptToken, h.DeletionGeneration, h.TransportSHA256, h.ByteSize, h.ExpiresAt,
		h.DeliveryPolicyVersion, h.ContentEncoding, h.ResultHash, h.ResultSchemaVersion, h.ResultHashSpecification,
		string(h.Counts), string(h.SectionDigests), h.ManifestHash, now); err != nil {
		return err
	}
	var same bool
	if err := s.scope.Scan(ctx, s.pool, `
SELECT payload_id=$2 AND compute_job_id=$3 AND attempt_token=$4::uuid AND deletion_generation=$5
  AND transport_sha256=$6 AND byte_size=$7 AND payload_expires_at=$8 AND result_hash=$9
  AND result_delivery_policy_version=$10 AND content_encoding=$11
FROM trading_normalization_result_staging WHERE run_id=$1::uuid`,
		[]any{runID, h.PayloadID, h.JobID, h.AttemptToken, h.DeletionGeneration, h.TransportSHA256, h.ByteSize,
			h.ExpiresAt, h.ResultHash, h.DeliveryPolicyVersion, h.ContentEncoding}, &same); err != nil {
		return err
	}
	if !same {
		return domain.ResultError{Code: domain.ItemConflict}
	}
	return nil
}

// StageItems writes one batch. A stored identity with other content is a conflict.
func (s *DispatchStore) StageItems(ctx context.Context, runID string, items []domain.StagedItem) error {
	for _, item := range items {
		rows, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_normalization_staged_items AS t
 (run_id,section_type,item_identity,item_sort_key,item_sha256,item_json)
VALUES ($1::uuid,$2,$3,$4,$5,$6::jsonb)
ON CONFLICT (run_id,section_type,item_identity) DO UPDATE SET item_sort_key=EXCLUDED.item_sort_key
WHERE t.item_sha256=EXCLUDED.item_sha256`,
			runID, item.Section, item.Identity, domain.SortKey(item.Identity), item.ContentHash, item.JSON)
		if err != nil {
			return err
		}
		if rows != 1 {
			return domain.ResultError{Code: domain.ItemConflict}
		}
	}
	return nil
}

func (s *DispatchStore) SaveStageBase(ctx context.Context, runID, base string) error {
	if _, err := s.scope.Exec(ctx, s.pool, `UPDATE trading_normalization_result_staging SET base_json=$2::jsonb
WHERE run_id=$1::uuid AND base_json IS NULL AND state='RECEIVING'`, runID, base); err != nil {
		return err
	}
	var same bool
	if err := s.scope.Scan(ctx, s.pool, `SELECT base_json=$2::jsonb FROM trading_normalization_result_staging
WHERE run_id=$1::uuid`, []any{runID, base}, &same); err != nil {
		return err
	}
	if !same {
		return domain.ResultError{Code: domain.ItemConflict}
	}
	return nil
}

func (s *DispatchStore) DiscardStage(ctx context.Context, runID string) error {
	_, err := s.scope.Exec(ctx, s.pool, `DELETE FROM trading_normalization_result_staging WHERE run_id=$1::uuid`, runID)
	return err
}

func (s *DispatchStore) RetryResult(ctx context.Context, c persistence.ClaimedDispatch, code string,
	next, now time.Time,
) (bool, error) {
	return s.changeDispatch(ctx, c, now, `next_attempt_at=$4,last_failure_code=$5`, next, code)
}

// RememberFailure keeps the claim, unlike every other dispatch change.
func (s *DispatchStore) RememberFailure(ctx context.Context, c persistence.ClaimedDispatch, code string, now time.Time) (bool, error) {
	rows, err := s.scope.Exec(ctx, s.pool, `UPDATE trading_normalization_dispatches SET last_failure_code=$4,updated_at=$3
WHERE id=$1::uuid AND lease_owner=$2::uuid AND lease_expires_at>$3 AND status='RESULT_READY'`,
		c.DispatchID, c.LeaseOwner, now, code)
	return rows == 1, err
}
