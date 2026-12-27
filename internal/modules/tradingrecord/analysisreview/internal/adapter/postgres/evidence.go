package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"

	"github.com/jackc/pgx/v5"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisreview"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/rawretention"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

const (
	executionRecord   = "EXECUTION"
	feeRecord         = "FEE"
	reportedPnlRecord = "VENUE_REPORTED_PNL"
	summaryRecord     = "VENUE_POSITION_SUMMARY"
)

// allocationRecords are the types of the records of an allocation, in the order they are shown.
var allocationRecords = []string{executionRecord, feeRecord, reportedPnlRecord}

// The published allocations of a unit and their evidence are arrays of the same IDs in the same order, so a page is
// the same range of both. The IDs of the unit's evidence that no allocation names are found among all of them.
const unitEvidenceSQL = `
WITH unit AS MATERIALIZED (
  SELECT r.target_version_set_json#>>'{reconstruction,evidenceSchemaVersion}' AS schema_version,
    u.unit_json->'allocations' AS published,x.engine_input_json->'allocationEvidence' AS evidence,
    x.engine_input_json->'evidenceRecordIds' AS records,
    jsonb_build_object('first',$4::bigint,'last',$4::bigint+$5::bigint-1) AS page
  FROM trading_ledger_revisions r
  JOIN trading_books b ON b.id=r.trading_book_id AND b.owner_member_id=$1
  JOIN trading_ledger_review_units u ON u.revision_id=r.id AND u.review_unit_id=$3
  LEFT JOIN trading_ledger_analytics_supplement x ON x.revision_id=r.id AND x.review_unit_id=u.review_unit_id
  WHERE r.id=$2::uuid)
SELECT schema_version,
  CASE WHEN jsonb_typeof(published)='array' THEN jsonb_array_length(published) END,
  CASE WHEN jsonb_typeof(evidence)='array' THEN jsonb_array_length(evidence) END,
  jsonb_path_query_array(published,'$[$first to $last]',page),
  jsonb_path_query_array(evidence,'$[$first to $last]',page),
  (SELECT coalesce(array_agg(id),'{}') FROM (
    SELECT id#>>'{}' AS id FROM jsonb_path_query(records,'$[*]') id
    EXCEPT
    SELECT id#>>'{}' FROM jsonb_path_query(evidence,'$[*].evidenceRecordIds[*]') id) unallocated)
FROM unit`

// maxOffset is more elements than a stored array can have, and an index jsonpath accepts.
const maxOffset = 1 << 30

func (r *Reader) UnitEvidence(ctx context.Context, ownerID int64, revisionID string, query contract.EvidenceQuery) (
	contract.UnitEvidence, error,
) {
	var schemaVersion *string
	var published, evidence *int64
	var publishedPage, evidencePage []byte
	var unallocated []string
	err := r.scope.Scan(ctx, r.pool, unitEvidenceSQL,
		[]any{ownerID, revisionID, query.UnitID, min(query.Offset, maxOffset), query.Limit},
		&schemaVersion, &published, &evidence, &publishedPage, &evidencePage, &unallocated)
	if errors.Is(err, pgx.ErrNoRows) {
		return contract.UnitEvidence{}, contract.ErrNotFound
	}
	if err != nil {
		return contract.UnitEvidence{}, err
	}
	if schemaVersion == nil || *schemaVersion == "" || published == nil || evidence == nil ||
		*published != *evidence || len(unallocated) > 1 {
		return contract.UnitEvidence{}, contract.ErrIntegrity
	}

	page, err := decodeAllocations(publishedPage, evidencePage)
	if err != nil {
		return contract.UnitEvidence{}, err
	}
	ids := slices.Clone(unallocated)
	for _, allocation := range page {
		ids = append(ids, allocation.recordIDs...)
	}
	stored, err := r.evidenceRecords(ctx, revisionID, ids)
	if err != nil {
		return contract.UnitEvidence{}, err
	}

	out := contract.UnitEvidence{
		SchemaVersion: *schemaVersion, Total: *published, Allocations: make([]contract.AllocationEvidence, 0, len(page)),
	}
	for _, id := range unallocated {
		direct := stored[id]
		if direct.Record.Type != summaryRecord {
			return contract.UnitEvidence{}, contract.ErrIntegrity
		}
		out.Direct = &direct
	}
	for _, allocation := range page {
		if err := allocation.attach(stored); err != nil {
			return contract.UnitEvidence{}, err
		}
		out.Allocations = append(out.Allocations, allocation.AllocationEvidence)
	}

	return out, nil
}

const evidenceRecordsSQL = `
SELECT m.record_id,m.source_evidence_snapshot_id,t.record_json,e.evidence_json,d.id::text,
  d.retention_status='DELETED',` + rawretention.ReparseableAfter + `now()
FROM trading_ledger_revision_records m
LEFT JOIN trading_records t ON t.trading_book_id=m.trading_book_id AND t.record_id=m.record_id
  AND t.source_evidence_snapshot_id=m.source_evidence_snapshot_id
LEFT JOIN trading_source_evidence_snapshots e ON e.trading_book_id=m.trading_book_id
  AND e.snapshot_id=m.source_evidence_snapshot_id
LEFT JOIN trading_source_artifacts d ON d.id=e.source_artifact_id AND d.import_session_id=e.import_session_id
WHERE m.revision_id=$1::uuid AND m.record_id=ANY($2::text[])`

// evidenceRecords reads every named record with its source row, by record ID.
func (r *Reader) evidenceRecords(ctx context.Context, revisionID string, ids []string) (
	map[string]contract.DirectEvidence, error,
) {
	stored := make(map[string]contract.DirectEvidence, len(ids))
	if len(ids) == 0 {
		return stored, nil
	}
	err := r.scope.ReadRows(ctx, r.pool, evidenceRecordsSQL, []any{revisionID, ids}, func(rows pgx.Rows) error {
		for rows.Next() {
			var id, rowID string
			var record, row []byte
			var artifact *string
			var deleted, reparseable *bool
			if err := rows.Scan(&id, &rowID, &record, &row, &artifact, &deleted, &reparseable); err != nil {
				return err
			}
			if artifact == nil || deleted == nil || reparseable == nil {
				return contract.ErrIntegrity
			}

			var one contract.DirectEvidence
			var err error
			if one.Record, err = decodeRecord(id, rowID, record); err != nil {
				return err
			}
			if one.Row, err = decodeSourceRow(rowID, *artifact, row); err != nil {
				return err
			}
			one.Row.RawDeleted, one.Row.RawReparseAvailable = *deleted, *reparseable
			stored[id] = one
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if _, found := stored[id]; !found {
			return nil, contract.ErrIntegrity
		}
	}

	return stored, nil
}

// pagedAllocation is an allocation whose records are still to be read.
type pagedAllocation struct {
	contract.AllocationEvidence
	recordIDs []string
}

type allocationRow struct {
	ID          string       `json:"allocationId"`
	RecordID    string       `json:"recordId"`
	Action      string       `json:"action"`
	Quantity    *quantityRow `json:"allocatedQuantity"`
	Fee         *moneyRow    `json:"allocatedFee"`
	ReportedPnl *moneyRow    `json:"allocatedReportedPnl"`
}

type allocationEvidenceRow struct {
	ID        string   `json:"allocationId"`
	RecordIDs []string `json:"evidenceRecordIds"`
}

// decodeAllocations pairs the published allocations of a page with their evidence. The amounts are the published
// ones: where one of them is missing, that of the evidence does not take its place.
func decodeAllocations(published, evidence []byte) ([]pagedAllocation, error) {
	var rows []allocationRow
	var evidenceRows []allocationEvidenceRow
	if json.Unmarshal(published, &rows) != nil || json.Unmarshal(evidence, &evidenceRows) != nil ||
		len(rows) != len(evidenceRows) {
		return nil, contract.ErrIntegrity
	}

	page := make([]pagedAllocation, 0, len(rows))
	for i, row := range rows {
		if row.ID == "" || row.ID != evidenceRows[i].ID || row.RecordID == "" || row.Action == "" ||
			i > 0 && canonicaljson.CompareUTF16(rows[i-1].ID, row.ID) >= 0 {
			return nil, contract.ErrIntegrity
		}
		quantity, err := quantity(row.Quantity)
		if err != nil || quantity == nil {
			return nil, contract.ErrIntegrity
		}
		fee, err := money(row.Fee)
		if err != nil {
			return nil, err
		}
		reportedPnl, err := money(row.ReportedPnl)
		if err != nil {
			return nil, err
		}
		page = append(page, pagedAllocation{
			AllocationEvidence: contract.AllocationEvidence{
				ID: row.ID, ExecutionID: row.RecordID, Action: row.Action,
				Quantity: *quantity, Fee: fee, ReportedPnl: reportedPnl,
			},
			recordIDs: evidenceRows[i].RecordIDs,
		})
	}

	return page, nil
}

// attach adds the records and their source rows. An allocation has one record of each type and no other, and its
// execution is the one it takes from.
func (a *pagedAllocation) attach(stored map[string]contract.DirectEvidence) error {
	if len(a.recordIDs) != len(allocationRecords) {
		return contract.ErrIntegrity
	}
	rows := map[string]contract.SourceRow{}
	for _, recordType := range allocationRecords {
		at := slices.IndexFunc(a.recordIDs, func(id string) bool { return stored[id].Record.Type == recordType })
		if at < 0 {
			return contract.ErrIntegrity
		}
		one := stored[a.recordIDs[at]]
		a.Records = append(a.Records, one.Record)
		if _, repeated := rows[one.Row.ID]; !repeated {
			rows[one.Row.ID] = one.Row
			a.Rows = append(a.Rows, one.Row)
		}
	}
	if a.Records[0].ID != a.ExecutionID {
		return contract.ErrIntegrity
	}
	slices.SortFunc(a.Rows, func(x, y contract.SourceRow) int { return canonicaljson.CompareUTF16(x.ID, y.ID) })

	return nil
}

func decodeRecord(id, rowID string, stored []byte) (contract.Record, error) {
	var row struct {
		ID         string       `json:"recordId"`
		Type       string       `json:"recordType"`
		OccurredAt *string      `json:"occurredAt"`
		OpenedAt   *string      `json:"openedAt"`
		ClosedAt   *string      `json:"closedAt"`
		Price      *quantityRow `json:"price"`
		RowID      string       `json:"sourceEvidenceSnapshotId"`
	}
	if json.Unmarshal(stored, &row) != nil || row.ID != id || row.RowID != rowID || row.Type == "" {
		return contract.Record{}, contract.ErrIntegrity
	}
	price, err := quantity(row.Price)
	if err != nil {
		return contract.Record{}, err
	}

	return contract.Record{
		ID: row.ID, Type: row.Type, OccurredAt: row.OccurredAt, OpenedAt: row.OpenedAt, ClosedAt: row.ClosedAt,
		Price: price, RowID: row.RowID,
	}, nil
}

// The number of a trade or an order leaves the service only as its alias. A stored text of another form may be the
// number itself, so it is refused and not shown.
var (
	tradeAlias = regexp.MustCompile(`^tra_[A-Za-z0-9_-]+$`)
	orderAlias = regexp.MustCompile(`^ord_[A-Za-z0-9_-]+$`)
	rowHash    = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func decodeSourceRow(id, artifactID string, stored []byte) (contract.SourceRow, error) {
	var row struct {
		ID                   string  `json:"snapshotId"`
		ArtifactID           string  `json:"coreArtifactId"`
		ArtifactRole         string  `json:"artifactRole"`
		Number               int64   `json:"sourceRowNumber"`
		Hash                 string  `json:"sourceRowHash"`
		Dialect              string  `json:"dialect"`
		MaskingPolicyVersion string  `json:"maskingPolicyVersion"`
		MaskedTradeID        *string `json:"maskedTradeId"`
		MaskedOrderID        *string `json:"maskedOrderId"`
		Fields               []struct {
			Name  string  `json:"name"`
			Value *string `json:"value"`
		} `json:"allowlistedFields"`
		CapturedAt string `json:"capturedAt"`
	}
	if json.Unmarshal(stored, &row) != nil || row.ID != id || row.ArtifactID != artifactID ||
		row.ArtifactRole == "" || row.Number < 1 || !rowHash.MatchString(row.Hash) || row.Dialect == "" ||
		row.MaskingPolicyVersion == "" || row.CapturedAt == "" || row.Fields == nil ||
		row.MaskedTradeID != nil && !tradeAlias.MatchString(*row.MaskedTradeID) ||
		row.MaskedOrderID != nil && !orderAlias.MatchString(*row.MaskedOrderID) {
		return contract.SourceRow{}, contract.ErrIntegrity
	}

	fields := make([]contract.SourceField, 0, len(row.Fields))
	for _, field := range row.Fields {
		if field.Name == "" || field.Value == nil {
			return contract.SourceRow{}, contract.ErrIntegrity
		}
		fields = append(fields, contract.SourceField{Name: field.Name, Value: *field.Value})
	}

	return contract.SourceRow{
		ID: row.ID, ArtifactID: row.ArtifactID, ArtifactRole: row.ArtifactRole, Number: row.Number, Hash: row.Hash,
		Dialect: row.Dialect, MaskingPolicyVersion: row.MaskingPolicyVersion, MaskedTradeID: row.MaskedTradeID,
		MaskedOrderID: row.MaskedOrderID, Fields: fields, CapturedAt: row.CapturedAt,
	}, nil
}
