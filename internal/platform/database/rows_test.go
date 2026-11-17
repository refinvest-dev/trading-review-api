package database

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

func TestReadRowsClosesEveryExitAndPreservesFailure(t *testing.T) {
	for _, mode := range []string{
		"consume",
		"early return",
		"callback error",
		"row error",
		"scan error",
		"panic",
		"cancel",
		"nil callback",
	} {
		t.Run(mode, func(t *testing.T) {
			db := postgres.Open(t)
			runner, _ := NewRunner(db.Pool, Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) { t.Error("cleanup failed") }})
			marker := errors.New("callback failure")
			var captured pgx.Rows
			var panicked any
			var got error
			func() {
				defer func() { panicked = recover() }()

				got = runner.Run(context.Background(), func(ctx context.Context, scope *Scope) error {
					sql := "SELECT generate_series(1,3)"
					if mode == "row error" {
						sql = "SELECT 10/(g-2) FROM generate_series(1,3) g"
					}

					ctx, cancel := context.WithCancel(ctx)
					defer cancel()

					consume := func(rows pgx.Rows) error {
						captured = rows

						switch mode {
						case "early return":
							return nil
						case "callback error":
							return marker
						case "panic":
							panic(marker)
						case "cancel":
							cancel()
							return ctx.Err()
						}

						for rows.Next() {
							var value int
							if mode == "scan error" {
								var bad struct{}
								return rows.Scan(&bad)
							}

							if err := rows.Scan(&value); err != nil {
								return err
							}
						}

						return nil // ReadRows must still propagate rows.Err().
					}
					if mode == "nil callback" {
						consume = nil
					}

					if err := scope.ReadRows(ctx, db.Pool, sql, nil, consume); err != nil {
						return err
					}

					var value int
					return scope.Scan(ctx, db.Pool, "SELECT 1", nil, &value)
				})
			}()

			switch mode {
			case "consume", "early return":
				if got != nil {
					t.Fatal(got)
				}
			case "panic":
				if panicked != marker {
					t.Fatal("panic replaced", panicked)
				}
			case "callback error":
				if !errors.Is(got, marker) {
					t.Fatal("cause lost", got)
				}
			case "cancel":
				if !errors.Is(got, context.Canceled) {
					t.Fatal("cancel lost", got)
				}
			case "nil callback":
				if !errors.Is(got, ErrInvalidConfig) {
					t.Fatal(got)
				}
			default:
				if got == nil {
					t.Fatal("row failure became success")
				}
			}

			if captured != nil && captured.Next() {
				t.Fatal("rows escaped open")
			}

			if db.Pool.Stat().AcquiredConns() != 0 {
				t.Fatal("connection leaked")
			}

			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()

			if _, err := db.Pool.Exec(ctx, "SELECT 1"); err != nil {
				t.Fatal("pool unusable after cleanup", err)
			}
		})
	}
}

func TestReadRowsRequiresMatchingLiveScope(t *testing.T) {
	db := postgres.Open(t)
	runner, _ := NewRunner(db.Pool, Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) {}})
	consume := func(rows pgx.Rows) error { return nil }
	var absent *Scope
	if err := absent.ReadRows(context.Background(), db.Pool, "SELECT 1", nil, consume); !errors.Is(err, ErrNoTx) {
		t.Fatal(err)
	}

	var saved *Scope
	err := runner.Run(context.Background(), func(ctx context.Context, s *Scope) error {
		saved = s
		if err := s.ReadRows(ctx, db.Other, "SELECT 1", nil, consume); !errors.Is(err, ErrForeignPool) {
			t.Fatal(err)
		}

		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if err := s.ReadRows(cancelled, db.Pool, "SELECT 1", nil, consume); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := saved.ReadRows(context.Background(), db.Pool, "SELECT 1", nil, consume); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
}
