// Package analysisreview is what Analysis shows of the published Revision a Run analysed (ADR-106). It is an
// in-process capability bound to the caller's read transaction, not an HTTP contract or proof of authentication.
package analysisreview

import (
	"context"
	"encoding/json"
	"errors"
)

var (
	// ErrNotFound covers a Revision that is absent or owned by someone else.
	ErrNotFound  = errors.New("analysed revision not found")
	ErrIntegrity = errors.New("stored revision facts are inconsistent")
)

// Revision holds facts that never change after the Revision was published.
type Revision struct {
	Capability []string
	// QualitySummary is the public TradingQualityReport. It grows with the validation issues of the import.
	QualitySummary json.RawMessage
}

// Reader does not judge the access to the Book or ImportSession of a Revision; analysisaccess does.
type Reader interface {
	Revision(ctx context.Context, ownerID int64, revisionID string) (Revision, error)
	// Capability reads only that fact of the Revision.
	Capability(ctx context.Context, ownerID int64, revisionID string) ([]string, error)
}
