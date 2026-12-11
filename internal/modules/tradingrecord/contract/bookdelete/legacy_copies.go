package bookdelete

import (
	"context"
	"errors"
	"time"
)

type LegacyCopyKind uint8

const (
	LegacyRevisionFiles LegacyCopyKind = iota + 1
	LegacyResultSpool
)

type LegacyCopyTarget struct {
	Kind       LegacyCopyKind
	RevisionID string
}

type LegacyCopyPlan struct {
	Target        LegacyCopyTarget
	ExecuteBefore time.Time
}

// PurgeLegacyCopy removes scoped Revision files or checks the shared spool.
type PurgeLegacyCopy func(context.Context, LegacyCopyTarget) (CopyResult, error)

var ErrLegacyCopyUnavailable = errors.New("Book deletion legacy copy storage unavailable")
