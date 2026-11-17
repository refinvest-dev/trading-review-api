package transactions_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/analysis"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/record"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/testdb"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/txscope"
)

func counts(t *testing.T, pool *pgxpool.Pool, key string, expected int) {
	t.Helper()

	for _, table := range []string{"operations", "records", "analyses", "ack_outbox"} {
		var n int
		if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM "+table+" WHERE key=$1", key).Scan(&n); err != nil {
			t.Fatal(err)
		}

		if n != expected {
			t.Fatalf("%s: got %d rows, want %d", table, n, expected)
		}
	}
}

func TestTransactionCandidates(t *testing.T) {
	for _, mode := range []string{"explicit_scope", "bound_capability"} {
		t.Run(mode, func(t *testing.T) {
			db := testdb.Open(t)
			runner := txscope.New(db.Pool)
			records, analyses := record.New(db.Pool), analysis.New(db.Pool)
			perform := func(ctx context.Context, scope *txscope.Scope, key string, fail bool) error {
				var fresh bool
				var err error
				if mode == "explicit_scope" {
					fresh, err = records.Start(ctx, scope, key)
				} else {
					fresh, err = records.Bind(scope).Start(ctx, key)
				}

				if err != nil || !fresh {
					return err
				}

				if fail {
					return errors.New("analysis fixture failed after record")
				}

				if mode == "explicit_scope" {
					return analyses.Complete(ctx, scope, key)
				}

				return analyses.Bind(scope).Complete(ctx, key)
			}
			t.Run("same_tx_commit_and_idempotent_replay", func(t *testing.T) {
				for i := 0; i < 2; i++ {
					err := runner.Run(context.Background(), func(ctx context.Context, scope *txscope.Scope) error {
						return perform(ctx, scope, "success", false)
					})
					if err != nil {
						t.Fatal(err)
					}
				}

				counts(t, db.Pool, "success", 1)
				var a, b int64
				if err := db.Pool.QueryRow(context.Background(), "SELECT r.txid,a.txid FROM records r JOIN analyses a USING(key) WHERE key='success'").Scan(&a, &b); err != nil {
					t.Fatal(err)
				}

				if a != b {
					t.Fatal("modules did not share the actual PostgreSQL transaction")
				}
			})
			t.Run("analysis_failure_rolls_back_record_and_idempotency", func(t *testing.T) {
				err := runner.Run(context.Background(), func(ctx context.Context, scope *txscope.Scope) error { return perform(ctx, scope, "failure", true) })
				if err == nil {
					t.Fatal("expected failure")
				}

				counts(t, db.Pool, "failure", 0)
			})
			t.Run("callback_error_rolls_back_both_and_outbox", func(t *testing.T) {
				cause := errors.New("callback rejected")
				err := runner.Run(context.Background(), func(ctx context.Context, scope *txscope.Scope) error {
					if err := perform(ctx, scope, "callback", false); err != nil {
						return err
					}

					return cause
				})
				if !errors.Is(err, cause) {
					t.Fatal("callback cause was lost")
				}

				counts(t, db.Pool, "callback", 0)
			})
			t.Run("uncommitted_results_are_not_visible", func(t *testing.T) {
				err := runner.Run(context.Background(), func(ctx context.Context, scope *txscope.Scope) error {
					if err := perform(ctx, scope, "visibility", false); err != nil {
						return err
					}

					counts(t, db.Other, "visibility", 0)
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}

				counts(t, db.Pool, "visibility", 1)
			})
			t.Run("cancellation_after_writes_rolls_back", func(t *testing.T) {
				parent, cancel := context.WithCancel(context.Background())
				defer cancel()

				err := runner.Run(parent, func(ctx context.Context, scope *txscope.Scope) error {
					if err := perform(ctx, scope, "cancel", false); err != nil {
						return err
					}

					cancel()
					return nil
				})
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("expected cancellation, got %v", err)
				}

				counts(t, db.Pool, "cancel", 0)
			})
			t.Run("panic_rolls_back_and_preserves_value", func(t *testing.T) {
				marker := &struct{ value string }{"fixture panic"}
				func() {
					defer func() {
						if recover() != marker {
							t.Error("original panic not propagated")
						}
					}()

					_ = runner.Run(context.Background(), func(ctx context.Context, scope *txscope.Scope) error {
						if err := perform(ctx, scope, "panic", false); err != nil {
							return err
						}

						panic(marker)
					})
					t.Error("panic was swallowed")
				}()
				counts(t, db.Pool, "panic", 0)
			})
			t.Run("nested_run_is_rejected", func(t *testing.T) {
				err := runner.Run(context.Background(), func(ctx context.Context, scope *txscope.Scope) error {
					return runner.Run(ctx, func(context.Context, *txscope.Scope) error { return nil })
				})
				if !errors.Is(err, txscope.ErrNested) {
					t.Fatalf("expected nested rejection, got %v", err)
				}
			})
			t.Run("missing_scope_has_no_pool_fallback", func(t *testing.T) {
				err := perform(context.Background(), nil, "missing", false)
				if !errors.Is(err, txscope.ErrNoTx) {
					t.Fatalf("expected missing Tx, got %v", err)
				}

				counts(t, db.Pool, "missing", 0)
			})
			t.Run("foreign_pool_is_rejected", func(t *testing.T) {
				foreign := record.New(db.Other)
				err := runner.Run(context.Background(), func(ctx context.Context, scope *txscope.Scope) error {
					var err error
					if mode == "explicit_scope" {
						_, err = foreign.Start(ctx, scope, "foreign")
					} else {
						_, err = foreign.Bind(scope).Start(ctx, "foreign")
					}

					return err
				})
				if !errors.Is(err, txscope.ErrForeignPool) {
					t.Fatalf("expected pool identity rejection, got %v", err)
				}

				counts(t, db.Pool, "foreign", 0)
			})
			t.Run("escaped_scope_capability_and_context_are_closed", func(t *testing.T) {
				var saved *txscope.Scope
				var savedContext context.Context
				var capability record.Capability
				err := runner.Run(context.Background(), func(ctx context.Context, scope *txscope.Scope) error {
					saved, savedContext, capability = scope, ctx, records.Bind(scope)
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}

				var late error
				if mode == "explicit_scope" {
					_, late = records.Start(context.Background(), saved, "escaped")
				} else {
					_, late = capability.Start(context.Background(), "escaped")
				}

				if !errors.Is(late, txscope.ErrClosed) {
					t.Fatalf("escaped scope accepted: %v", late)
				}

				if err := runner.Run(savedContext, func(context.Context, *txscope.Scope) error { return nil }); !errors.Is(err, txscope.ErrClosed) {
					t.Fatal("closed transaction context reused")
				}

				counts(t, db.Pool, "escaped", 0)
			})
		})
	}
}
