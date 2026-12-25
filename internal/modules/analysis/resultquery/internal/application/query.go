// Package application reads the published results of Analysis Runs (ADR-106).
package application

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strconv"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/resultquery/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisaccess"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisreview"
)

type Service struct{ withTx port.Tx }

func New(withTx port.Tx) *Service { return &Service{withTx: withTx} }

func (s *Service) Review(ctx context.Context, q contract.ReviewQuery) (contract.Review, error) {
	if q.OwnerID <= 0 {
		return contract.Review{}, contract.ErrInvalidArgument
	}

	var review contract.Review
	err := s.withTx(ctx, func(ctx context.Context, reader port.Reader, record port.Record) error {
		run, result, err := find(ctx, reader, record.Access, q.OwnerID, q.RunID)
		if err != nil {
			return err
		}
		revision, err := record.Review.Revision(ctx, q.OwnerID, run.RevisionID)
		if err != nil {
			return recordError(err)
		}
		metrics, err := metricsOf(ctx, reader, run, result, revision.Capability, domain.MetricIDs())
		if err != nil {
			return err
		}

		review = contract.Review{
			RunID:              run.ID,
			RevisionID:         run.RevisionID,
			ResultHash:         result.ResultHash,
			EvidenceHash:       result.EvidenceHash,
			VersionSet:         bytes.Clone(run.VersionSet),
			AnalysisConfig:     bytes.Clone(run.Config),
			AnalysisConfigHash: run.ConfigHash,
			Basis:              metrics[0].Basis,
			CapabilitySnapshot: revision.Capability,
			QualitySummary:     revision.QualitySummary,
			Metrics:            metrics,
			// A Run completes at the moment its result is published.
			PublishedAt: *run.CompletedAt,
		}
		return nil
	})
	if err != nil {
		return contract.Review{}, err
	}

	return review, nil
}

func (s *Service) Metric(ctx context.Context, q contract.MetricQuery) (contract.Metric, error) {
	if q.OwnerID <= 0 || !slices.Contains(domain.MetricIDs(), q.MetricID) {
		return contract.Metric{}, contract.ErrInvalidArgument
	}

	var metric contract.Metric
	err := s.withTx(ctx, func(ctx context.Context, reader port.Reader, record port.Record) error {
		run, result, err := find(ctx, reader, record.Access, q.OwnerID, q.RunID)
		if err != nil {
			return err
		}
		capability, err := record.Review.Capability(ctx, q.OwnerID, run.RevisionID)
		if err != nil {
			return recordError(err)
		}
		metrics, err := metricsOf(ctx, reader, run, result, capability, []string{q.MetricID})
		if err != nil {
			return err
		}

		metric = metrics[0]
		return nil
	})
	if err != nil {
		return contract.Metric{}, err
	}

	return metric, nil
}

// find is the judgement every result query shares: the owner's Run, the current access to it, its state and then
// its published result.
func find(
	ctx context.Context, reader port.Reader, access analysisaccess.Access, ownerID int64, runID string,
) (domain.Run, domain.PublishedResult, error) {
	if err := reader.RequireSnapshot(ctx); err != nil {
		return domain.Run{}, domain.PublishedResult{}, err
	}
	run, err := findRun(ctx, reader, access, ownerID, runID)
	if err != nil {
		return domain.Run{}, domain.PublishedResult{}, err
	}

	switch run.Status {
	case domain.StatusCompleted:
	case domain.StatusFailed:
		return domain.Run{}, domain.PublishedResult{}, contract.ErrFailed
	default:
		return domain.Run{}, domain.PublishedResult{}, contract.ErrNotReady
	}

	result, found, err := reader.PublishedResultByRunID(ctx, run.ID)
	if err != nil {
		return domain.Run{}, domain.PublishedResult{}, err
	}
	if !found || result.Validate() != nil {
		return domain.Run{}, domain.PublishedResult{}, contract.ErrIntegrity
	}

	return run, result, nil
}

// findRun tells a missing Run from a blocked one only to its owner.
func findRun(
	ctx context.Context, reader port.Reader, access analysisaccess.Access, ownerID int64, runID string,
) (domain.Run, error) {
	// The Run ID is opaque to callers, so another spelling names no Run.
	id, err := strconv.ParseInt(runID, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != runID {
		return domain.Run{}, contract.ErrNotFound
	}
	run, found, err := reader.FindByID(ctx, ownerID, id)
	if err != nil {
		return domain.Run{}, err
	}
	if !found {
		return domain.Run{}, contract.ErrNotFound
	}

	if err := access.CheckBook(ctx, ownerID, run.BookID); err != nil {
		return domain.Run{}, recordError(err)
	}
	blocked, err := access.BlockedSessions(ctx, ownerID, run.BookID, []int64{run.SessionID})
	if err != nil {
		return domain.Run{}, recordError(err)
	}
	if len(blocked) != 0 {
		return domain.Run{}, contract.ErrDeleted
	}

	if run.ID != id || run.OwnerID != ownerID || run.Validate() != nil {
		return domain.Run{}, contract.ErrIntegrity
	}

	return run, nil
}

// recordError follows from the stored Run: its Book and Revision exist, so one that is not there is a fault and
// not a missing resource.
func recordError(err error) error {
	switch {
	case errors.Is(err, analysisaccess.ErrDeleted):
		return contract.ErrDeleted
	case errors.Is(err, analysisaccess.ErrNotFound), errors.Is(err, analysisaccess.ErrIntegrity),
		errors.Is(err, analysisreview.ErrNotFound), errors.Is(err, analysisreview.ErrIntegrity):
		return contract.ErrIntegrity
	default:
		return err
	}
}
