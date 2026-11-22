package identity

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func TestPureAllocationErrorPrioritizesUncertaintyAndHidesDriverCauses(t *testing.T) {
	private := errors.New("private driver SQL and credential marker")
	if got := allocationError(errors.Join(private, database.ErrCommitUnknown, context.Canceled)); got != ErrUncertain {
		t.Fatal("UNKNOWN was hidden by cancellation")
	}

	if got := allocationError(errors.Join(private, database.ErrRollbackCleanup, context.DeadlineExceeded)); got != ErrUncertain {
		t.Fatal("cleanup uncertainty was hidden")
	}

	if got := allocationError(private); got != ErrUnavailable {
		t.Fatal("raw driver cause escaped")
	}

	if got := allocationError(errors.Join(private, ErrState)); got != ErrState {
		t.Fatal("state error leaked private cause")
	}
	if got := allocationError(errors.Join(ErrState, database.ErrRollbackCleanup)); got != ErrUncertain {
		t.Fatal("missing state hid cleanup uncertainty")
	}
	if got := allocationError(context.Canceled); got != context.Canceled {
		t.Fatal("known cancellation lost")
	}
}

func TestPureSnowflakeCoreCompatibleVectorsAndBoundaries(t *testing.T) {
	s, id, err := next(7, state{10, 3}, epochMillis+10)
	if err != nil || id != 41971716 || s != (state{10, 4}) {
		t.Fatal("Core epoch/node/sequence vector changed")
	}

	s, id, err = next(7, state{10, maxSequence}, epochMillis+11)
	if err != nil || id != 46166016 || s.sequence != 0 {
		t.Fatal("new millisecond did not reset sequence")
	}

	_, id, err = next(1023, state{maxMillis, maxSequence - 1}, epochMillis+maxMillis)
	if err != nil || id != math.MaxInt64 {
		t.Fatal("maximum positive ID not preserved")
	}

	for _, tc := range []struct {
		previous state
		at       int64
		want     error
	}{
		{state{-1, 0}, epochMillis - 1, ErrClock},
		{state{11, 0}, epochMillis + 10, ErrClock},
		{state{10, maxSequence}, epochMillis + 10, ErrSequenceExhausted},
		{state{10, 0}, epochMillis + maxMillis + 1, ErrClock},
		{state{-2, 0}, epochMillis + 10, ErrState},
		{state{-1, 1}, epochMillis + 10, ErrState},
		{state{10, maxSequence + 1}, epochMillis + 10, ErrState},
		{state{-1, 0}, epochMillis, ErrClock},
	} {
		if _, id, err := next(0, tc.previous, tc.at); id != 0 || !errors.Is(err, tc.want) {
			t.Fatal("invalid clock/state returned an ID")
		}
	}
}

func TestPureSnowflakeConstructorRequiresExplicitResourcesAndNode(t *testing.T) {
	pool := &pgxpool.Pool{}
	runner, err := database.NewRunner(pool, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) {}})
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		pool    *pgxpool.Pool
		runner  *database.Runner
		node    int64
		timeout time.Duration
	}{
		{nil, runner, 1, time.Second},
		{pool, nil, 1, time.Second},
		{pool, runner, -1, time.Second},
		{pool, runner, 1024, time.Second},
		{pool, runner, 1, 0},
	} {
		if got, err := NewSnowflake(tc.pool, tc.runner, tc.node, tc.timeout); got != nil ||
			!errors.Is(err, ErrInvalidConfig) {
			t.Fatal("unsafe allocator configuration accepted")
		}
	}
}
