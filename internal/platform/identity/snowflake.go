// Package identity owns technical ID allocation, not domain ID meaning.
package identity

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

const (
	epochMillis int64 = 1704067200000 // 2024-01-01T00:00:00Z, compatible with Core.
	maxMillis   int64 = (1 << 41) - 1
	maxSequence int64 = (1 << 12) - 1
)

var (
	ErrInvalidConfig     = errors.New("invalid snowflake allocator configuration")
	ErrClock             = errors.New("snowflake clock outside valid monotonic range")
	ErrSequenceExhausted = errors.New("snowflake millisecond sequence exhausted")
	ErrState             = errors.New("invalid persisted snowflake state")
	ErrUnavailable       = errors.New("snowflake allocator unavailable")
	ErrUncertain         = errors.New("snowflake allocation outcome uncertain; no ID returned")
)

// Snowflake instances coordinate through one durable row per node.
// The pool/Runner remain owned by composition. No node default or schema creation occurs here.
type Snowflake struct {
	pool    *pgxpool.Pool
	runner  *database.Runner
	node    int64
	timeout time.Duration
}

func NewSnowflake(pool *pgxpool.Pool, runner *database.Runner, node int64, timeout time.Duration) (*Snowflake, error) {
	if pool == nil || runner == nil || node < 0 || node > 1023 || timeout <= 0 {
		return nil, ErrInvalidConfig
	}

	return &Snowflake{
		pool:    pool,
		runner:  runner,
		node:    node,
		timeout: timeout,
	}, nil
}

type state struct{ millis, sequence int64 }

func next(node int64, previous state, wallMillis int64) (state, int64, error) {
	if node < 0 ||
		node > 1023 ||
		previous.millis < -1 ||
		previous.millis > maxMillis ||
		previous.sequence < 0 ||
		previous.sequence > maxSequence ||
		(previous.millis == -1 &&
			previous.sequence != 0) {
		return state{}, 0, ErrState
	}
	if wallMillis < epochMillis ||
		wallMillis-epochMillis > maxMillis ||
		wallMillis-epochMillis < previous.millis {
		return state{}, 0, ErrClock
	}

	s := state{millis: wallMillis - epochMillis}
	if s.millis == previous.millis {
		if previous.sequence == maxSequence {
			return state{}, 0, ErrSequenceExhausted
		}

		s.sequence = previous.sequence + 1
	}

	id := s.millis<<22 | node<<12 | s.sequence
	if id <= 0 {
		return state{}, 0, ErrClock
	}

	return s, id, nil
}

// Next commits allocation before returning. Call outside the business transaction; gaps are intentional.
// A missing state table is an error, never an in-memory/random/UUID fallback.
func (g *Snowflake) Next(ctx context.Context) (int64, error) {
	if g == nil || g.pool == nil || g.runner == nil {
		return 0, ErrInvalidConfig
	}

	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()

	var id int64
	err := g.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
		if _, err := scope.Exec(ctx, g.pool, `INSERT INTO trading_review_snowflake_nodes(node_id,last_millisecond,sequence)
VALUES($1,-1,0) ON CONFLICT(node_id) DO NOTHING`, g.node); err != nil {
			return err
		}

		var previous state
		var isolation string
		if err := scope.Scan(
			ctx,
			g.pool,
			`SELECT last_millisecond,sequence,current_setting('transaction_isolation')
FROM trading_review_snowflake_nodes WHERE node_id=$1 FOR UPDATE`,
			[]any{g.node},
			&previous.millis,
			&previous.sequence,
			&isolation,
		); err != nil {
			return err
		}

		if isolation != "read committed" {
			return ErrInvalidConfig
		}
		// Measure after the row lock; transaction_timestamp() may predate lock waiting.
		var wall int64
		if err := scope.Scan(ctx, g.pool, `SELECT floor(extract(epoch FROM clock_timestamp())*1000)::bigint`, nil, &wall); err != nil {
			return err
		}

		current, allocated, err := next(g.node, previous, wall)
		if err != nil {
			return err
		}

		count, err := scope.Exec(
			ctx,
			g.pool,
			`UPDATE trading_review_snowflake_nodes SET last_millisecond=$2,sequence=$3 WHERE node_id=$1`,
			g.node,
			current.millis,
			current.sequence,
		)
		if err != nil {
			return err
		}

		if count != 1 {
			return ErrState
		}

		id = allocated
		return nil
	})
	if err != nil {
		return 0, allocationError(err)
	}

	return id, nil
}

func allocationError(err error) error {
	if errors.Is(err, database.ErrCommitUnknown) || errors.Is(err, database.ErrRollbackCleanup) {
		return ErrUncertain
	}

	for _, allowed := range []error{
		ErrInvalidConfig,
		ErrClock,
		ErrState,
		ErrSequenceExhausted,
		context.Canceled,
		context.DeadlineExceeded,
		database.ErrNested,
		database.ErrClosed,
	} {
		if errors.Is(err, allowed) {
			return allowed
		}
	}

	return ErrUnavailable
}
