// Package analyticsrevision reads published Revisions from PostgreSQL.
package analyticsrevision

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analyticsrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

var _ persistence.AnalyticsRevisionReader = (*Reader)(nil)

type Reader struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func New(pool *pgxpool.Pool, scope *database.Scope) *Reader { return &Reader{pool: pool, scope: scope} }

// visible is the Revision $1 while owner $2 can see it. Each statement below repeats it, so the check
// and the rows come from one snapshot.
const visible = `WITH visible AS (
SELECT r.id FROM trading_ledger_revisions r
JOIN trading_import_sessions s ON s.id=r.import_session_id AND s.trading_book_id=r.trading_book_id
JOIN trading_books b ON b.id=r.trading_book_id
JOIN trading_accounts a ON a.id=b.account_id AND a.owner_member_id=b.owner_member_id
WHERE r.id=$1::uuid AND b.owner_member_id=$2 AND s.owner_member_id=$2
  AND b.status='ACTIVE' AND a.status='ACTIVE' AND s.status='ACCEPTED' AND NOT s.deletion_pending
  AND NOT EXISTS (SELECT 1 FROM trading_deleted_resources d WHERE d.owner_member_id=$2
    AND ((d.target_type='TRADING_ACCOUNT' AND d.target_id=a.id)
      OR (d.target_type='TRADING_BOOK' AND d.target_id=b.id)
      OR (d.target_type='TRADING_IMPORT_SESSION' AND d.target_id=s.id))))`

const headerSQL = visible + `
SELECT r.result_schema_version,r.result_hash_specification_version,
  r.target_version_set_json->'normalizer'->>'canonicalSchemaVersion',
  r.target_version_set_json->'reconstruction'->>'reviewUnitSchemaVersion',
  r.ledger_content_hash,r.reconciliation_manifest_hash,
  (SELECT d->>'sectionHash' FROM jsonb_array_elements(r.section_digests_json) d WHERE d->>'sectionType'=$3),
  r.reconciliation_manifest_json::text,r.capability_json::text,n.instrument_terms_json::text,
  (r.counts_json->>'canonicalRecordCount')::bigint,(r.counts_json->>'reviewUnitCount')::bigint
FROM visible v
JOIN trading_ledger_revisions r ON r.id=v.id
JOIN trading_normalization_runs n ON n.id=r.run_id AND n.import_session_id=r.import_session_id`

func (r *Reader) Revision(ctx context.Context, owner account.OwnerID, revisionID string) (
	persistence.AnalyticsRevisionHeader, error,
) {
	var header persistence.AnalyticsRevisionHeader
	var canonical, reviewUnit, supplement pgtype.Text
	var manifest, capabilities, terms string
	out := &header.Revision
	err := r.scope.Scan(ctx, r.pool, headerSQL,
		[]any{revisionID, int64(owner), normalization.AnalyticsInputSupplement},
		&header.ResultSchemaVersion, &header.ResultHashSpecificationVersion, &canonical, &reviewUnit,
		&out.LedgerContentHash, &out.ManifestHash, &supplement, &manifest, &capabilities, &terms,
		&out.CanonicalRecordCount, &out.ReviewUnitCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return persistence.AnalyticsRevisionHeader{}, query.ErrNotFound
	}
	if err != nil {
		return persistence.AnalyticsRevisionHeader{}, err
	}

	out.ID = revisionID
	out.CanonicalSchemaVersion, out.ReviewUnitSchemaVersion = canonical.String, reviewUnit.String
	out.SupplementHash = supplement.String
	out.ManifestJSON = []byte(manifest)
	if json.Unmarshal([]byte(capabilities), &out.Capabilities) != nil {
		return persistence.AnalyticsRevisionHeader{}, query.ErrIntegrity
	}
	if out.Instruments, err = instruments(terms); err != nil {
		return persistence.AnalyticsRevisionHeader{}, err
	}

	return header, nil
}

func instruments(raw string) ([]query.Instrument, error) {
	var stored []struct {
		InstrumentID        string `json:"instrumentId"`
		VenueSymbol         string `json:"venueSymbol"`
		SettlementAsset     string `json:"settlementAsset"`
		QuantityStep        string `json:"quantityStep"`
		PriceTick           string `json:"priceTick"`
		ContractMultiplier  string `json:"contractMultiplier"`
		SettlementPrecision *int64 `json:"settlementPrecision"`
		TermsVersion        string `json:"instrumentTermsVersion"`
	}
	if json.Unmarshal([]byte(raw), &stored) != nil {
		return nil, query.ErrIntegrity
	}

	out := make([]query.Instrument, len(stored))
	for i, term := range stored {
		if term.InstrumentID == "" || term.VenueSymbol == "" || term.SettlementAsset == "" ||
			term.QuantityStep == "" || term.PriceTick == "" || term.ContractMultiplier == "" ||
			term.TermsVersion == "" || term.SettlementPrecision == nil || *term.SettlementPrecision < 0 {
			return nil, query.ErrIntegrity
		}
		out[i] = query.Instrument{
			InstrumentID: term.InstrumentID, VenueSymbol: term.VenueSymbol,
			SettlementAsset: term.SettlementAsset, QuantityStep: term.QuantityStep, PriceTick: term.PriceTick,
			ContractMultiplier: term.ContractMultiplier, TermsVersion: term.TermsVersion,
			SettlementPrecision: *term.SettlementPrecision,
		}
	}

	return out, nil
}

// Each page query selects its keys first and joins the rows afterwards, so a missing row shows as
// NULL instead of shortening the page. The count tells an empty page from an invisible Revision.
const (
	recordsSQL = visible + `, page AS (
SELECT m.record_id AS key,m.trading_book_id,m.source_evidence_snapshot_id
FROM visible v JOIN trading_ledger_revision_records m ON m.revision_id=v.id
WHERE m.record_id COLLATE "C">$3 ORDER BY m.record_id COLLATE "C" LIMIT $4)
SELECT g.n,p.key,p.source_evidence_snapshot_id,t.record_json::text
FROM (SELECT count(*) AS n FROM visible) g
LEFT JOIN page p ON true
LEFT JOIN trading_records t ON t.trading_book_id=p.trading_book_id AND t.record_id=p.key
  AND t.source_evidence_snapshot_id=p.source_evidence_snapshot_id
ORDER BY p.key COLLATE "C"`

	referencesSQL = visible + `, page AS (
SELECT m.record_id AS key,m.trading_book_id,m.source_evidence_snapshot_id
FROM visible v JOIN trading_ledger_revision_records m ON m.revision_id=v.id
WHERE m.record_id COLLATE "C">$3 ORDER BY m.record_id COLLATE "C" LIMIT $4)
SELECT g.n,p.key,e.snapshot_id,e.source_artifact_id::text,e.source_row_number,e.evidence_json->>'sourceRowHash'
FROM (SELECT count(*) AS n FROM visible) g
LEFT JOIN page p ON true
LEFT JOIN trading_source_evidence_snapshots e ON e.trading_book_id=p.trading_book_id
  AND e.snapshot_id=p.source_evidence_snapshot_id
ORDER BY p.key COLLATE "C"`

	engineInputsSQL = visible + `, page AS (
SELECT x.review_unit_id AS key,x.engine_input_json::text AS body
FROM visible v JOIN trading_ledger_analytics_supplement x ON x.revision_id=v.id
WHERE x.review_unit_id COLLATE "C">$3 ORDER BY x.review_unit_id COLLATE "C" LIMIT $4)
SELECT g.n,p.key,p.body
FROM (SELECT count(*) AS n FROM visible) g
LEFT JOIN page p ON true
ORDER BY p.key COLLATE "C"`
)

func (r *Reader) Records(ctx context.Context, owner account.OwnerID, revisionID, after string, size int) (
	[]query.Record, error,
) {
	out := make([]query.Record, 0, size)
	err := r.page(ctx, recordsSQL, []any{revisionID, int64(owner), after, size},
		func(rows pgx.Rows, found *int64) error {
			var key, snapshot, body pgtype.Text
			if err := rows.Scan(found, &key, &snapshot, &body); err != nil {
				return err
			}
			if !key.Valid {
				return nil
			}
			if !snapshot.Valid || !body.Valid {
				return query.ErrIntegrity
			}
			out = append(out, query.Record{RecordID: key.String, SnapshotID: snapshot.String, JSON: []byte(body.String)})
			return nil
		})
	if err != nil {
		return nil, err
	}

	return out, nil
}

func (r *Reader) SourceReferences(ctx context.Context, owner account.OwnerID, revisionID, after string, size int) (
	[]query.SourceReference, error,
) {
	out := make([]query.SourceReference, 0, size)
	err := r.page(ctx, referencesSQL, []any{revisionID, int64(owner), after, size},
		func(rows pgx.Rows, found *int64) error {
			var key, snapshot, artifact, hash pgtype.Text
			var row pgtype.Int8
			if err := rows.Scan(found, &key, &snapshot, &artifact, &row, &hash); err != nil {
				return err
			}
			if !key.Valid {
				return nil
			}
			if !snapshot.Valid || !artifact.Valid || !row.Valid || !hash.Valid {
				return query.ErrIntegrity
			}
			out = append(out, query.SourceReference{
				RecordID: key.String, SnapshotID: snapshot.String, CoreArtifactID: artifact.String,
				SourceRowNumber: row.Int64, SourceRowHash: hash.String,
			})
			return nil
		})
	if err != nil {
		return nil, err
	}

	return out, nil
}

func (r *Reader) EngineInputs(ctx context.Context, owner account.OwnerID, revisionID, after string, size int) (
	[]query.EngineInput, error,
) {
	out := make([]query.EngineInput, 0, size)
	err := r.page(ctx, engineInputsSQL, []any{revisionID, int64(owner), after, size},
		func(rows pgx.Rows, found *int64) error {
			var key, body pgtype.Text
			if err := rows.Scan(found, &key, &body); err != nil {
				return err
			}
			if key.Valid {
				out = append(out, query.EngineInput{ReviewUnitID: key.String, JSON: []byte(body.String)})
			}
			return nil
		})
	if err != nil {
		return nil, err
	}

	return out, nil
}

// page reads one statement whose first column counts the visible Revision.
func (r *Reader) page(ctx context.Context, sql string, args []any, scan func(pgx.Rows, *int64) error) error {
	var found int64
	err := r.scope.ReadRows(ctx, r.pool, sql, args, func(rows pgx.Rows) error {
		for rows.Next() {
			if err := scan(rows, &found); err != nil {
				return err
			}
		}
		return rows.Err()
	})
	if err == nil && found != 1 {
		err = query.ErrNotFound
	}

	return err
}
