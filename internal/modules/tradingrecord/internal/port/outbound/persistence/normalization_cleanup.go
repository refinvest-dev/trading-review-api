package persistence

import "context"

// CleanupStore removes normalization working rows that no later step reads. Each call is one statement.
type CleanupStore interface {
	// DiscardFinishedStages removes up to limit stages of Runs that reached a terminal status.
	DiscardFinishedStages(ctx context.Context, limit int) (int, error)
	// DiscardSettledAcknowledgements removes up to limit finished acknowledgements of deleted Sessions.
	DiscardSettledAcknowledgements(ctx context.Context, limit int) (int, error)
}
