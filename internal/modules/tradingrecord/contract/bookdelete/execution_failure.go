package bookdelete

import "time"

type ExecutionFailureKind uint8

const (
	DependencyFailure ExecutionFailureKind = iota + 1
	DeadlineFailure
)

type FailureDecision struct {
	Terminal   bool
	RetryAfter time.Duration
}

// ExecutionFailure reports the disposition after the failure transaction committed.
type ExecutionFailure struct {
	Decision FailureDecision
	Cause    error
}

func (e *ExecutionFailure) Error() string {
	if e.Decision.Terminal {
		return "Book deletion execution failed"
	}
	return "Book deletion execution retry scheduled"
}

func (e *ExecutionFailure) Unwrap() error { return e.Cause }
