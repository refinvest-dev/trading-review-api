// Package runquery is the in-process contract of pollTradingAnalysisStatus and listTradingAnalysisRuns
// (ADR-102). It is not an HTTP contract or proof of authentication.
package runquery

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
)

var (
	ErrInvalidArgument = errors.New("invalid analysis run query")
	// ErrNotFound covers a Run or Book that is absent or owned by someone else.
	ErrNotFound = errors.New("analysis run or book not found")
	// ErrDeleted is an owned Run or Book whose ImportSession, Book or Account is being deleted, is
	// deleted or is inactive.
	ErrDeleted     = errors.New("analysis run or book is deleted or inactive")
	ErrIntegrity   = errors.New("stored analysis is inconsistent")
	ErrUnavailable = errors.New("analysis query unavailable")
)

// The page rules of ADR-093.
const (
	DefaultPageSize = 20
	MaxPageSize     = 100
	MaxPage         = 1<<31 - 1
)

// GetQuery is a request of a caller whose identity was verified. OwnerID is not a proof of it.
type GetQuery struct {
	OwnerID int64
	RunID   string
}

type ListQuery struct {
	OwnerID int64
	BookID  string
	Page    int64
	Size    int32
}

// Page is ordered by createdAt descending and then by Run ID ascending. Total counts every Run of the
// Book that is not blocked by a deletion.
type Page struct {
	Items []admission.Run
	Page  int64
	Size  int32
	Total int64
}

type (
	Get  func(context.Context, GetQuery) (admission.Run, error)
	List func(context.Context, ListQuery) (Page, error)
)
