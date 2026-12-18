package storage

import (
	"context"
	"errors"
	"io"
)

// ErrResultSpool covers an unavailable workspace and a Run whose temporary copies were deleted.
var ErrResultSpool = errors.New("result spool is unavailable")

// ResultSpool holds one downloaded payload on disk, encrypted with a key kept only in memory.
type ResultSpool interface {
	io.Writer
	// Reader returns the written bytes from the start. The caller closes it before Close.
	Reader() (io.ReadCloser, error)
	// Close removes the copy and releases the Run workspace.
	Close() error
}

type ResultSpools interface {
	Create(ctx context.Context, runID string) (ResultSpool, error)
}
