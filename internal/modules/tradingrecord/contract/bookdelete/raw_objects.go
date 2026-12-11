package bookdelete

import (
	"context"
	"errors"
	"time"
)

type RawObjectTarget struct {
	ArtifactID int64
	SessionID  int64
	Role       string
	ObjectKey  string
}

type RawObjectPlan struct {
	Target        RawObjectTarget
	Ready         bool
	ExecuteBefore time.Time
}

// PurgeRawObject confirms one original Object's absence in the prepared roots.
type PurgeRawObject func(context.Context, RawObjectTarget) (CopyResult, error)

type RawStorageResult uint8

const (
	// Pending and AlreadyRecorded leave the current lease available.
	RawStoragePending RawStorageResult = iota
	RawStorageAlreadyRecorded
	// Recorded releases the lease in the same transaction as the checkpoints.
	RawStorageRecorded
)

var ErrRawObjectStorageUnavailable = errors.New("Book deletion raw object storage unavailable")
