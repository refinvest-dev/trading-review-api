package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
)

// readListRows reads every row. A list query returns at least one row, even for an empty page.
func readListRows(rows pgx.Rows, readRow func(pgx.Rows) error) error {
	seen := false
	for rows.Next() {
		if err := readRow(rows); err != nil {
			return err
		}

		seen = true
	}

	if err := rows.Err(); err != nil {
		return err
	}
	if !seen {
		return query.ErrUnavailable
	}

	return nil
}

func listFailure(ctx context.Context, err error) error {
	if cause := ctx.Err(); cause != nil {
		err = errors.Join(cause, err)
	}

	return errors.Join(query.ErrUnavailable, err)
}
