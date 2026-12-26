package application

import (
	"context"
	"errors"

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

	references := result.References{Records: map[string]bool{}, Snapshots: map[string]bool{}}
	if references.Units, references.Allocations, err = manifestReferences(header); err != nil {
		return result.References{}, err
	}
	for after := ""; ; {
		rows, err := s.dependencies.Revisions.SourceReferences(ctx, analyticsrevision.PageRequest{
			Request: request, After: after, Size: s.settings.PageSize,
		})
		if err != nil {
			return result.References{}, revisionFailure(err)
		}
		for _, row := range rows {
			references.Records[row.RecordID] = true
			references.Snapshots[row.SnapshotID] = true
			after = row.RecordID
		}
		if len(rows) < s.settings.PageSize {
			break
		}
	}
	if int64(len(references.Records)) != header.CanonicalRecordCount {
		return result.References{}, errRevision
	}

	return references, nil
}

// manifestReferences reads the review units and their allocations of a manifest whose hash is the published one.
func manifestReferences(
	header analyticsrevision.Revision,
) (map[string]result.UnitFacts, map[result.Allocation]bool, error) {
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
	units, allocations := make(map[string]result.UnitFacts, len(items)), map[result.Allocation]bool{}
	for _, item := range items {
		unit, _ := item.(map[string]any)
		id, _ := unit["reviewUnitId"].(string)
		instrument, _ := unit["instrumentId"].(string)
		direction, _ := unit["direction"].(string)
		if _, repeated := units[id]; repeated || id == "" || instrument == "" || direction == "" {
			return nil, nil, errRevision
		}
		units[id] = result.UnitFacts{InstrumentID: instrument, Direction: direction}

		rows, _ := unit["allocations"].([]any)
		for _, row := range rows {
			allocation, _ := row.(map[string]any)
			allocationID, _ := allocation["allocationId"].(string)
			if allocationID == "" {
				return nil, nil, errRevision
			}
			allocations[result.Allocation{UnitID: id, ID: allocationID}] = true
		}
	}
	if int64(len(units)) != header.ReviewUnitCount {
		return nil, nil, errRevision
	}

	return units, allocations, nil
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
