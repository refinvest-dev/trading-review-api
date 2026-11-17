package receiptstorage_test

import (
	"context"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func TestBoundedPagesRequireLiveSamePoolScope(t *testing.T) {
	h := setup(t)

	for _, inc := range []string{"inc-a", "inc-b", "inc-c"} {
		key := h.key
		key.tag = inc
		mustRun(t, h, func(ctx context.Context, s store) error {
			_, err := s.admit(ctx, 1, key, inc)
			return err
		})
	}

	var captured store
	var callbackCtx context.Context
	mustRun(t, h, func(ctx context.Context, s store) error {
		captured = s
		callbackCtx = ctx
		first, err := s.page(ctx, "", 2)
		if err != nil {
			return err
		}

		if len(first) != 2 || first[0] != "inc-a" || first[1] != "inc-b" {
			t.Error("bounded stable page mismatch")
		}

		next, err := s.page(ctx, first[1], 2)
		if err != nil {
			return err
		}

		if len(next) != 1 || next[0] != "inc-c" {
			t.Error("bounded cursor page mismatch")
		}

		_, err = (store{pool: h.other, scope: s.scope}).page(ctx, "", 1)
		requireError(t, err, database.ErrForeignPool)
		_, err = s.page(ctx, "", 0)
		requireError(t, err, errBound)
		_, err = s.page(ctx, "", 5)
		requireError(t, err, errBound)
		err = h.runner.Run(ctx, func(context.Context, *database.Scope) error { return nil })
		requireError(t, err, database.ErrNested)
		return nil
	})
	_, err := captured.page(h.ctx, "", 1)
	requireError(t, err, database.ErrClosed)
	_, err = (store{pool: h.pool}).page(h.ctx, "", 1)
	requireError(t, err, database.ErrNoTx)
	err = h.runner.Run(callbackCtx, func(context.Context, *database.Scope) error { return nil })
	requireError(t, err, database.ErrClosed)
	ctx, cancel := context.WithCancel(h.ctx)
	err = h.runner.Run(ctx, func(ctx context.Context, s *database.Scope) error {
		cancel()
		_, err := h.bind(s).page(ctx, "", 1)
		return err
	})
	requireError(t, err, context.Canceled)
	if n := h.pool.Stat().AcquiredConns(); n != 0 {
		t.Fatalf("transactional Scan connection leak: %d", n)
	}
}

func TestReadOnlyRowsCloseAfterEarlyExitReturnsConnection(t *testing.T) {
	h := setup(t)
	admitted(t, h, "inc-a")
	// Ordinary read-only Pool query, deliberately not claimed as a Tx-bound Rows API.
	for range 8 {
		rows, err := h.pool.Query(h.ctx, "SELECT incarnation FROM rs_slot ORDER BY incarnation LIMIT $1", 2)
		if err != nil {
			t.Fatal(err)
		}

		if !rows.Next() {
			rows.Close()
			t.Fatal("missing fixture row")
		}

		var inc string
		if err := rows.Scan(&inc); err != nil {
			rows.Close()
			t.Fatal(err)
		}

		rows.Close()
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}

		if h.pool.Stat().AcquiredConns() != 0 {
			t.Fatal("early Rows.Close did not return connection")
		}
	}

	ctx, cancel := context.WithCancel(h.ctx)
	cancel()
	rows, err := h.pool.Query(ctx, "SELECT incarnation FROM rs_slot LIMIT 2")
	if rows != nil {
		rows.Close()
	}

	requireError(t, err, context.Canceled)
	if h.pool.Stat().AcquiredConns() != 0 {
		t.Fatal("cancelled read leaked connection")
	}
}
