package importcreate_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
)

func TestImportMissingAllocatorRollsBackFenceAndKeepsOriginalReceipt(t *testing.T) {
	h := setup(t)
	if _, err := h.pool.Exec(h.ctx, `CREATE TABLE trading_review_snowflake_nodes(
node_id smallint PRIMARY KEY CHECK(node_id BETWEEN 0 AND 1023),last_millisecond bigint NOT NULL CHECK(last_millisecond BETWEEN -1 AND 2199023255551),
sequence integer NOT NULL CHECK(sequence BETWEEN 0 AND 4095),CHECK(last_millisecond>=0 OR sequence=0))`); err != nil {
		t.Fatal(err)
	}
	g, err := identity.NewSnowflake(h.pool, h.runner, 35, time.Second)
	if err != nil {
		t.Fatal(err)
	}

	calls := 0
	create := h.creator(t, func(o *tradingrecord.ImportCreationOptions) {
		o.NextID = func(ctx context.Context) (int64, error) {
			calls++
			return g.Next(ctx)
		}
	})

	if result, err := create(h.ctx, request()); err != command.ErrUnavailable || result != (command.Result{}) || calls != 1 {
		t.Fatal("missing node not safely rejected", err)
	}
	nativeCounts(t, h, 0, 0)
	var nodes int
	if err := h.pool.QueryRow(h.ctx, `SELECT count(*) FROM trading_review_snowflake_nodes`).Scan(&nodes); err != nil || nodes != 0 {
		t.Fatal("node initialized in request", err)
	}

	// Explicit test-only preparation; neither the creator nor generator does it.
	if _, err := h.pool.Exec(h.ctx, `INSERT INTO trading_review_snowflake_nodes VALUES(35,-1,0)`); err != nil {
		t.Fatal(err)
	}
	original, err := create(h.ctx, request())
	if err != nil {
		t.Fatal(err)
	}
	nativeCounts(t, h, 1, 3)

	if _, err := h.pool.Exec(h.ctx, `DELETE FROM trading_review_snowflake_nodes WHERE node_id=35`); err != nil {
		t.Fatal(err)
	}
	if replay, err := create(h.ctx, request()); err != nil || replay != original || calls != 2 {
		t.Fatal("original receipt consulted allocator", err)
	}

	next := request()
	next.Key = "new-key"
	if result, err := create(h.ctx, next); err != command.ErrUnavailable || result != (command.Result{}) || calls != 3 {
		t.Fatal("missing node recreated", err)
	}

	nativeCounts(t, h, 1, 3)
}

func TestImportUncertainIDIsNotBusinessUnknownOrCancellation(t *testing.T) {
	h := setup(t)
	create := h.creator(t, func(o *tradingrecord.ImportCreationOptions) {
		o.NextID = func(context.Context) (int64, error) {
			return 12345, errors.Join(identity.ErrUncertain, context.Canceled)
		}
	})

	if result, err := create(h.ctx, request()); err != command.ErrUnavailable || result != (command.Result{}) || errors.Is(err, command.ErrOutcomeUnknown) {
		t.Fatal("ID uncertainty became business outcome/cancellation", err)
	}
	nativeCounts(t, h, 0, 0)
}
