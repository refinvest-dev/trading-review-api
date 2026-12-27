package application

import (
	"context"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/resultquery/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisreview"
)

// Evidence reads what a unit was made from. It is the same whatever the Metric and role: a result is published only
// when each membership of the unit lists all of it (ADR-108).
func (s *Service) Evidence(ctx context.Context, q contract.EvidenceQuery) (contract.EvidencePage, error) {
	if q.OwnerID <= 0 || q.Page < 0 || q.Page > contract.MaxPage || q.Size < 1 || q.Size > contract.MaxPageSize {
		return contract.EvidencePage{}, contract.ErrInvalidArgument
	}

	page := contract.EvidencePage{UnitID: q.UnitID, Page: q.Page, Size: q.Size}
	err := s.withTx(ctx, func(ctx context.Context, reader port.Reader, record port.Record) error {
		run, _, err := find(ctx, reader, record.Access, q.OwnerID, q.RunID)
		if err != nil {
			return err
		}
		if err := requireUnit(ctx, reader, run, q.UnitID); err != nil {
			return err
		}
		memberships, err := reader.UnitMemberships(ctx, run.ID, q.UnitID)
		if err != nil {
			return err
		}
		// A result names a unit by a membership, also when it classifies the unit.
		if len(memberships) == 0 {
			return contract.ErrIntegrity
		}
		evidence, err := record.Review.UnitEvidence(ctx, q.OwnerID, run.RevisionID, analysisreview.EvidenceQuery{
			UnitID: q.UnitID, Offset: q.Page * int64(q.Size), Limit: q.Size,
		})
		if err != nil {
			return recordError(err)
		}

		page.RunID, page.RevisionID, page.SchemaVersion = run.ID, run.RevisionID, evidence.SchemaVersion
		page.Memberships, page.Total = memberships, evidence.Total
		page.Items = make([]contract.AllocationEvidence, 0, len(evidence.Allocations))
		for _, allocation := range evidence.Allocations {
			page.Items = append(page.Items, allocationOf(allocation))
		}
		if direct := evidence.Direct; direct != nil {
			page.Direct = &contract.DirectEvidence{Record: recordOf(direct.Record), Row: rowOf(direct.Row)}
		}
		return nil
	})
	if err != nil {
		return contract.EvidencePage{}, err
	}

	return page, nil
}

func allocationOf(stored analysisreview.AllocationEvidence) contract.AllocationEvidence {
	allocation := contract.AllocationEvidence{
		ID: stored.ID, ExecutionID: stored.ExecutionID, Action: stored.Action,
		Quantity: contract.Quantity(stored.Quantity), Fee: (*contract.Money)(stored.Fee),
		ReportedPnl: (*contract.Money)(stored.ReportedPnl),
		Records:     make([]contract.EvidenceRecord, 0, len(stored.Records)),
		Rows:        make([]contract.SourceRow, 0, len(stored.Rows)),
	}
	for _, record := range stored.Records {
		allocation.Records = append(allocation.Records, recordOf(record))
	}
	for _, row := range stored.Rows {
		allocation.Rows = append(allocation.Rows, rowOf(row))
	}

	return allocation
}

func recordOf(stored analysisreview.Record) contract.EvidenceRecord {
	return contract.EvidenceRecord{
		ID: stored.ID, Type: stored.Type, OccurredAt: stored.OccurredAt, OpenedAt: stored.OpenedAt,
		ClosedAt: stored.ClosedAt, Price: (*contract.Quantity)(stored.Price), RowID: stored.RowID,
	}
}

func rowOf(stored analysisreview.SourceRow) contract.SourceRow {
	fields := make([]contract.SourceField, 0, len(stored.Fields))
	for _, field := range stored.Fields {
		fields = append(fields, contract.SourceField(field))
	}

	return contract.SourceRow{
		ID: stored.ID, ArtifactID: stored.ArtifactID, ArtifactRole: stored.ArtifactRole, Number: stored.Number,
		Hash: stored.Hash, Dialect: stored.Dialect, MaskingPolicyVersion: stored.MaskingPolicyVersion,
		MaskedTradeID: stored.MaskedTradeID, MaskedOrderID: stored.MaskedOrderID, Fields: fields,
		CapturedAt: stored.CapturedAt, RawDeleted: stored.RawDeleted, RawReparseAvailable: stored.RawReparseAvailable,
	}
}
