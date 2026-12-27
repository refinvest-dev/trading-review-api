package application

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	result "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analyticsrevision"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

// errRevision is a stored Revision that does not agree with itself or with the Run.
var errRevision = heldBy(heldBroken)

// references reads the IDs of the pinned Revision that a result may name.
func (s *Service) references(ctx context.Context, run domain.Run) (result.References, error) {
	request := analyticsrevision.Request{OwnerID: decimal(run.OwnerID), RevisionID: run.RevisionID}
	header, err := s.dependencies.Revisions.Revision(ctx, request)
	if err != nil {
		return result.References{}, revisionFailure(err)
	}
	if header.LedgerContentHash != run.LedgerContentHash || header.ManifestHash != run.ManifestHash {
		return result.References{}, errRevision
	}

	units, evidence, err := manifestUnits(header)
	if err != nil {
		return result.References{}, err
	}
	snapshots, err := s.recordSnapshots(ctx, request)
	if err != nil {
		return result.References{}, err
	}
	if int64(len(snapshots)) != header.CanonicalRecordCount {
		return result.References{}, errRevision
	}
	if err := s.addRecords(ctx, request, evidence, snapshots); err != nil {
		return result.References{}, err
	}

	records := make(map[string]bool, len(snapshots))
	for record := range snapshots {
		records[record] = true
	}

	return result.References{Units: units, Evidence: evidence, Records: records}, nil
}

// recordSnapshots reads the source evidence of every record of the Revision.
func (s *Service) recordSnapshots(ctx context.Context, request analyticsrevision.Request) (map[string]string, error) {
	snapshots := map[string]string{}
	for after := ""; ; {
		rows, err := s.dependencies.Revisions.SourceReferences(ctx, analyticsrevision.PageRequest{
			Request: request, After: after, Size: s.settings.PageSize,
		})
		if err != nil {
			return nil, revisionFailure(err)
		}
		for _, row := range rows {
			snapshots[row.RecordID] = row.SnapshotID
			after = row.RecordID
		}
		if len(rows) < s.settings.PageSize {
			return snapshots, nil
		}
	}
}

// addRecords gives each unit the records of its row of the normalization supplement and their source evidence.
func (s *Service) addRecords(ctx context.Context, request analyticsrevision.Request,
	evidence map[string]result.UnitEvidence, snapshots map[string]string,
) error {
	read := 0
	for after := ""; ; {
		rows, err := s.dependencies.Revisions.EngineInputs(ctx, analyticsrevision.PageRequest{
			Request: request, After: after, Size: s.settings.PageSize,
		})
		if err != nil {
			return revisionFailure(err)
		}
		for _, row := range rows {
			unit, known := evidence[row.ReviewUnitID]
			if !known {
				return errRevision
			}
			if unit.Records, unit.Snapshots, err = unitRecords(row.JSON, snapshots); err != nil {
				return err
			}
			evidence[row.ReviewUnitID] = unit
			after = row.ReviewUnitID
			read++
		}
		if len(rows) < s.settings.PageSize {
			break
		}
	}
	if read != len(evidence) {
		return errRevision
	}

	return nil
}

func unitRecords(engineInput []byte, snapshotOf map[string]string) (records, snapshots []string, err error) {
	var row struct {
		RecordIDs []string `json:"evidenceRecordIds"`
	}
	if json.Unmarshal(engineInput, &row) != nil || len(row.RecordIDs) == 0 {
		return nil, nil, errRevision
	}

	for _, record := range row.RecordIDs {
		snapshot, known := snapshotOf[record]
		if !known {
			return nil, nil, errRevision
		}
		snapshots = append(snapshots, snapshot)
	}
	records = sortedSet(row.RecordIDs)
	if len(records) != len(row.RecordIDs) {
		return nil, nil, errRevision
	}

	return records, sortedSet(snapshots), nil
}

// sortedSet orders the IDs as a result lists them, each once.
func sortedSet(ids []string) []string {
	slices.SortFunc(ids, canonicaljson.CompareUTF16)

	return slices.Compact(ids)
}

// manifestUnits reads the review units and their allocations of a manifest whose hash is the published one.
func manifestUnits(
	header analyticsrevision.Revision,
) (map[string]result.UnitFacts, map[string]result.UnitEvidence, error) {
	decoded, err := canonicaljson.Decode(string(header.ManifestJSON))
	if err != nil {
		return nil, nil, errRevision
	}
	manifest, _ := decoded.(map[string]any)
	declared := manifest["manifestHash"]
	delete(manifest, "manifestHash")
	if sum, err := canonicaljson.Hash(manifest); err != nil || declared != sum || sum != header.ManifestHash {
		return nil, nil, errRevision
	}

	items, _ := manifest["reviewUnits"].([]any)
	units := make(map[string]result.UnitFacts, len(items))
	evidence := make(map[string]result.UnitEvidence, len(items))
	for _, item := range items {
		unit, _ := item.(map[string]any)
		id, _ := unit["reviewUnitId"].(string)
		instrument, _ := unit["instrumentId"].(string)
		direction, _ := unit["direction"].(string)
		if _, repeated := units[id]; repeated || id == "" || instrument == "" || direction == "" {
			return nil, nil, errRevision
		}
		units[id] = result.UnitFacts{InstrumentID: instrument, Direction: direction}

		var allocations []string
		rows, _ := unit["allocations"].([]any)
		for _, row := range rows {
			allocation, _ := row.(map[string]any)
			allocationID, _ := allocation["allocationId"].(string)
			if allocationID == "" {
				return nil, nil, errRevision
			}
			allocations = append(allocations, allocationID)
		}
		evidence[id] = result.UnitEvidence{Allocations: sortedSet(allocations)}
	}
	if int64(len(units)) != header.ReviewUnitCount {
		return nil, nil, errRevision
	}

	return units, evidence, nil
}

// revisionFailure holds a Run whose Revision is damaged. A Revision that is gone or being deleted is judged under
// the locks, so it only ends this attempt.
func revisionFailure(err error) error {
	if errors.Is(err, analyticsrevision.ErrIntegrity) || errors.Is(err, analyticsrevision.ErrUnsupported) ||
		errors.Is(err, analyticsrevision.ErrInvalidArgument) {
		return errRevision
	}

	return waiting(waitingLocal)
}
