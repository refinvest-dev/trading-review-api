package compute

import (
	"context"
	"time"
)

type AckOutcome int

const (
	// AckRetry covers a lost answer: the same key and body are sent again.
	AckRetry AckOutcome = iota
	AckAccepted
	// AckRefused carries the safe code that ends the delivery.
	AckRefused
)

// NormalizationAck tells Compute what became of one payload. RecordedAt and the key stay the same on every
// delivery. CurrentDeletionGeneration is sent only for a discarded payload.
type NormalizationAck struct {
	Key, JobID                                    string
	SessionID                                     int64
	PayloadID, PayloadSHA256                      string
	ResultHash, AttemptToken                      string
	DeletionGeneration, CurrentDeletionGeneration int64
	Disposition                                   string
	RecordedAt                                    time.Time
}

type NormalizationAcknowledger interface {
	Acknowledge(context.Context, NormalizationAck) (AckOutcome, string)
}
