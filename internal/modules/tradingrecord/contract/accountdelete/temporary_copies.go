package accountdelete

import (
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

type TemporaryCopyKind string

const (
	RunCopy      TemporaryCopyKind = "RUN"
	SessionCopy  TemporaryCopyKind = "SESSION"
	RawSlotCopy  TemporaryCopyKind = "RAW_SLOT"
	ArtifactCopy TemporaryCopyKind = "ARTIFACT"
	RevisionCopy TemporaryCopyKind = "REVISION"
	LegacySpool  TemporaryCopyKind = "LEGACY_SPOOL"
)

type TemporaryCopyTarget struct {
	Kind     TemporaryCopyKind
	ID       string
	Role     string
	Session  int64
	Artifact bookdelete.ArtifactCopyTarget
}

type TemporaryCopyPlan struct {
	Target        TemporaryCopyTarget
	ExecuteBefore time.Time
}
