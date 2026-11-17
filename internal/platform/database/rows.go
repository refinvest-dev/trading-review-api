package database

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ReadRows consumes rows synchronously in this live Scope. Neither rows nor Scope
// may escape the callback or be used concurrently. Close also runs during panic.
func (s *Scope) ReadRows(
	ctx context.Context,
	pool *pgxpool.Pool,
	query string,
	args []any,
	consume func(pgx.Rows) error,
) error {
	if err := s.check(pool); err != nil {
		return err
	}

	if consume == nil {
		return ErrInvalidConfig
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	rows, err := s.tx.Query(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()

	err = consume(rows)
	rows.Close()
	return errors.Join(err, rows.Err())
}
