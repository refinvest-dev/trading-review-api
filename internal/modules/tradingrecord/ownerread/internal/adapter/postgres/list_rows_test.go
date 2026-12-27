package postgres

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
)

// stubRows has the given number of rows and fails where it is told to.
type stubRows struct {
	pgx.Rows
	left    int
	scanErr error
	endErr  error
}

func (r *stubRows) Next() bool {
	r.left--
	return r.left >= 0
}

func (r *stubRows) Scan(...any) error { return r.scanErr }

func (r *stubRows) Err() error { return r.endErr }

func TestReadListRows(t *testing.T) {
	broken := errors.New("broken")

	for _, tc := range []struct {
		name  string
		rows  stubRows
		read  error
		want  error
		calls int
	}{
		{"every row", stubRows{left: 3}, nil, nil, 3},
		{"no row", stubRows{}, nil, query.ErrUnavailable, 0},
		{"refused row", stubRows{left: 3}, broken, broken, 1},
		{"connection lost after a row", stubRows{left: 1, endErr: broken}, nil, broken, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			err := readListRows(&tc.rows, func(pgx.Rows) error {
				calls++
				return tc.read
			})
			if !errors.Is(err, tc.want) || calls != tc.calls {
				t.Fatal(calls, err)
			}
		})
	}
}

func TestListPagesKeepTheScanError(t *testing.T) {
	broken := errors.New("broken")
	rows := &stubRows{scanErr: broken}

	if err := (&accountListPage{size: 1}).readRow(rows); !errors.Is(err, broken) {
		t.Fatal("Account", err)
	}
	if err := (&bookListPage{size: 1}).readRow(rows); !errors.Is(err, broken) {
		t.Fatal("Book", err)
	}
}
