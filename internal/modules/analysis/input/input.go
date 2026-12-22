// Package input assembles the preparation of the two analysis input files and
// their identity from a published Revision (ADR-0008).
package input

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/analyticsinput"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/input/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analyticsrevision"
)

// defaultPageSize keeps one page of rows in memory while the input files are written.
const defaultPageSize = 500

// Options tunes the input preparation. The zero value is valid.
type Options struct {
	// PageSize bounds the Revision rows held at once; zero takes the default.
	PageSize int
}

// NewBuilder prepares the input files and identity of an analysis from published Revisions.
// It installs no route, Worker or storage.
func NewBuilder(revisions analyticsrevision.Reader, options Options) (analyticsinput.Build, error) {
	pageSize := options.PageSize
	if pageSize == 0 {
		pageSize = defaultPageSize
	}
	if revisions == nil || pageSize < 1 || pageSize > analyticsrevision.MaxPageSize {
		return nil, analyticsinput.ErrUnavailable
	}

	return application.NewBuilder(revisions, pageSize).Build, nil
}
