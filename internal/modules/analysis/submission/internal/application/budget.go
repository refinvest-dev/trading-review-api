package application

import "time"

// The retry budgets of D9-6, recorded on a Dispatch as ANALYSIS_PREPARATION_V1. They are defaults chosen
// before any measurement. A change of them needs a new name.
const (
	firstDelay = 5 * time.Second
	// Preparation and creates that stored nothing are retried until the preparation deadline.
	maxStageDelay = 5 * time.Minute
	// An unknown create is resent at most this often and then held.
	maxUnknownResends = 8
	maxUnknownDelay   = 2 * time.Minute
	maxRetryAfter     = 5 * time.Minute
	maxJitter         = 250 * time.Millisecond
)

// backoff is min(5s*2^attempt, limit) plus at most maxJitter.
func (s *Service) backoff(attempt int, limit time.Duration) time.Duration {
	delay := firstDelay
	for range attempt {
		if delay >= limit {
			break
		}
		delay *= 2
	}

	return min(delay, limit) + time.Duration(s.dependencies.Jitter()*float64(maxJitter))
}
