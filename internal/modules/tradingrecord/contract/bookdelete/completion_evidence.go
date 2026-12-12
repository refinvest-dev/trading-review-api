package bookdelete

import (
	"context"
	"time"
)

// CompletedBook identifies the exact original terminal receipt to verify.
type CompletedBook struct {
	RequestID   int64
	OwnerID     int64
	AccountID   int64
	BookID      int64
	Generation  int64
	Version     int64
	CompletedAt time.Time
}

type VerifyCompletedBook func(context.Context, CompletedBook) error
