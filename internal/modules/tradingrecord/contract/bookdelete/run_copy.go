package bookdelete

import (
	"context"
	"errors"
	"time"
)

type RunCopyPlan struct {
	RunID         string
	ExecuteBefore time.Time
}

type RunCopyResult uint8

const (
	RunCopyNoWork RunCopyResult = iota
	RunCopyPending
	RunCopyAbsent
)

// PurgeRunCopy may report RunCopyAbsent only after verifying the fenced workspace.
type PurgeRunCopy func(context.Context, string) (RunCopyResult, error)

var ErrRunWorkspaceUnavailable = errors.New("Book deletion Run workspace unavailable")
