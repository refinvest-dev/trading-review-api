// Package application reads Analysis Runs (ADR-102).
package application

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strconv"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/runquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/runquery/internal/port"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisaccess"
)

type Service struct{ withTx port.Tx }

func New(withTx port.Tx) *Service { return &Service{withTx: withTx} }

// Get tells a missing Run from a blocked one only to its owner.
func (s *Service) Get(ctx context.Context, q query.GetQuery) (contract.Run, error) {
	if q.OwnerID <= 0 {
		return contract.Run{}, query.ErrInvalidArgument
	}
	// The Run ID is opaque to callers, so another spelling names no Run.
	id, ok := canonicalID(q.RunID)
	if !ok {
		return contract.Run{}, query.ErrNotFound
	}

	var items []contract.Run
	err := s.withTx(ctx, func(ctx context.Context, reader port.Reader, access record.Access) error {
		run, err := get(ctx, reader, access, q.OwnerID, id)
		if err != nil {
			return err
		}
		items, err = views(ctx, reader, []domain.Run{run})
		return err
	})
	if err != nil {
		return contract.Run{}, err
	}

	return items[0], nil
}

func get(ctx context.Context, reader port.Reader, access record.Access, ownerID, id int64) (domain.Run, error) {
	if err := reader.RequireSnapshot(ctx); err != nil {
		return domain.Run{}, err
	}
	run, found, err := reader.FindByID(ctx, ownerID, id)
	if err != nil {
		return domain.Run{}, err
	}
	if !found {
		return domain.Run{}, query.ErrNotFound
	}

	// A stored Run has its Book, so a Book that is not there is a fault and not a missing resource.
	if err := access.CheckBook(ctx, ownerID, run.BookID); errors.Is(err, record.ErrNotFound) {
		return domain.Run{}, query.ErrIntegrity
	} else if err != nil {
		return domain.Run{}, accessError(err)
	}
	blocked, err := access.BlockedSessions(ctx, ownerID, run.BookID, []int64{run.SessionID})
	if err != nil {
		return domain.Run{}, accessError(err)
	}
	if len(blocked) != 0 {
		return domain.Run{}, query.ErrDeleted
	}

	if run.ID != id || run.OwnerID != ownerID || run.Validate() != nil {
		return domain.Run{}, query.ErrIntegrity
	}

	return run, nil
}

// List reads the Book guard, the total and the page from one snapshot.
func (s *Service) List(ctx context.Context, q query.ListQuery) (query.Page, error) {
	bookID, ok := canonicalID(q.BookID)
	if q.OwnerID <= 0 || !ok || q.Page < 0 || q.Page > query.MaxPage || q.Size < 1 || q.Size > query.MaxPageSize {
		return query.Page{}, query.ErrInvalidArgument
	}

	page := query.Page{Page: q.Page, Size: q.Size}
	err := s.withTx(ctx, func(ctx context.Context, reader port.Reader, access record.Access) error {
		var err error
		page.Items, page.Total, err = list(ctx, reader, access, q, bookID)
		return err
	})
	if err != nil {
		return query.Page{}, err
	}

	return page, nil
}

func list(
	ctx context.Context, reader port.Reader, access record.Access, q query.ListQuery, bookID int64,
) ([]contract.Run, int64, error) {
	if err := reader.RequireSnapshot(ctx); err != nil {
		return nil, 0, err
	}
	if err := access.CheckBook(ctx, q.OwnerID, bookID); err != nil {
		return nil, 0, accessError(err)
	}

	sessions, err := reader.SessionIDsByBookID(ctx, q.OwnerID, bookID)
	if err != nil {
		return nil, 0, err
	}
	var blocked []int64
	if len(sessions) != 0 {
		if blocked, err = access.BlockedSessions(ctx, q.OwnerID, bookID, sessions); err != nil {
			return nil, 0, accessError(err)
		}
	}
	total, err := reader.CountByBookID(ctx, q.OwnerID, bookID, blocked)
	if err != nil {
		return nil, 0, err
	}

	offset := q.Page * int64(q.Size)
	if offset >= total {
		return []contract.Run{}, total, nil
	}
	runs, err := reader.ListByBookID(ctx, q.OwnerID, bookID, blocked, offset, q.Size)
	if err != nil {
		return nil, 0, err
	}
	if int64(len(runs)) != min(int64(q.Size), total-offset) {
		return nil, 0, query.ErrIntegrity
	}

	for _, run := range runs {
		if run.OwnerID != q.OwnerID || run.BookID != bookID || slices.Contains(blocked, run.SessionID) ||
			run.Validate() != nil {
			return nil, 0, query.ErrIntegrity
		}
	}
	items, err := views(ctx, reader, runs)

	return items, total, err
}

// views projects validated Runs. The results of the COMPLETED ones are read together, and only when there is one.
func views(ctx context.Context, reader port.Reader, runs []domain.Run) ([]contract.Run, error) {
	var completed []int64
	for _, run := range runs {
		if run.Status == domain.StatusCompleted {
			completed = append(completed, run.ID)
		}
	}
	var results map[int64]domain.PublishedResult
	if len(completed) != 0 {
		var err error
		if results, err = reader.PublishedResultsByRunIDs(ctx, completed); err != nil {
			return nil, err
		}
	}

	items := make([]contract.Run, 0, len(runs))
	for _, run := range runs {
		if run.Status != domain.StatusCompleted {
			items = append(items, view(run, nil))
			continue
		}
		result, found := results[run.ID]
		if !found || result.Validate() != nil {
			return nil, query.ErrIntegrity
		}
		items = append(items, view(run, &result))
	}

	return items, nil
}

func accessError(err error) error {
	switch {
	case errors.Is(err, record.ErrNotFound):
		return query.ErrNotFound
	case errors.Is(err, record.ErrDeleted):
		return query.ErrDeleted
	case errors.Is(err, record.ErrIntegrity):
		return query.ErrIntegrity
	default:
		return err
	}
}

func canonicalID(value string) (int64, bool) {
	n, err := strconv.ParseInt(value, 10, 64)
	return n, err == nil && n > 0 && strconv.FormatInt(n, 10) == value
}

// view is the projection admission returns for the same Run.
func view(run domain.Run, result *domain.PublishedResult) contract.Run {
	out := contract.Run{
		ID:                 run.ID,
		BookID:             run.BookID,
		RevisionID:         run.RevisionID,
		Status:             run.Status,
		ProgressStage:      run.ProgressStage,
		VersionSet:         bytes.Clone(run.VersionSet),
		AnalysisConfig:     bytes.Clone(run.Config),
		AnalysisConfigHash: run.ConfigHash,
		QualityStatus:      run.QualityStatus,
		CreatedAt:          run.CreatedAt,
		UpdatedAt:          run.UpdatedAt,
		CompletedAt:        run.CompletedAt,
	}
	if run.Failure != nil {
		out.Failure = &contract.Failure{Code: run.Failure.Code, Retryable: run.Failure.Retryable}
	}
	if result != nil {
		out.Result = &contract.Result{
			ID: result.ID, ResultHash: result.ResultHash, EvidenceHash: result.EvidenceHash,
		}
	}

	return out
}
