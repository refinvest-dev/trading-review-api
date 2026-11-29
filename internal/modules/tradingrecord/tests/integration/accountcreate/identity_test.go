package accountcreate_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
)

func TestAccountIDPreparationErrorsAreSafeAndCreateNothing(t *testing.T) {
	for _, tc := range []struct {
		name        string
		cause, want error
	}{
		{"missing-state", identity.ErrState, command.ErrUnavailable},
		{"uncertain", errors.Join(identity.ErrUncertain, context.Canceled), command.ErrUnavailable},
		{"private", errors.New("private allocator detail"), command.ErrUnavailable},
		{"cancel", context.Canceled, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := setup(t)
			m, err := tradingrecord.New(h.pool)
			if err != nil {
				t.Fatal(err)
			}

			create, err := m.NewAccountCreator(h.runner, tradingrecord.AccountCreationOptions{
				NextID:         func(context.Context) (int64, error) { return 12345, tc.cause },
				Now:            func() time.Time { return metadata },
				AuthorizeOwner: func(context.Context, string) (int64, error) { return 1, nil },
			})
			if err != nil {
				t.Fatal(err)
			}

			if result, err := create(h.ctx, request()); err != tc.want || result != (command.Result{}) || errors.Is(err, command.ErrOutcomeUnknown) {
				t.Fatal("ID failure leaked or became a business outcome", err)
			}

			h.assertEmpty(t)
		})
	}
}

func TestAccountOriginalReceiptDoesNotNeedAllocatorState(t *testing.T) {
	h := setup(t)
	g, err := identity.NewSnowflake(h.pool, h.runner, 23, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	m, err := tradingrecord.New(h.pool)
	if err != nil {
		t.Fatal(err)
	}

	calls := 0
	create, err := m.NewAccountCreator(h.runner, tradingrecord.AccountCreationOptions{
		NextID: func(ctx context.Context) (int64, error) {
			calls++
			return g.Next(ctx)
		},
		Now:            func() time.Time { return metadata },
		AuthorizeOwner: func(context.Context, string) (int64, error) { return 1, nil },
	})
	if err != nil {
		t.Fatal(err)
	}

	original, err := create(h.ctx, request())
	if err != nil {
		t.Fatal(err)
	}

	if _, err := h.pool.Exec(h.ctx, `DELETE FROM trading_review_snowflake_nodes WHERE node_id=23`); err != nil {
		t.Fatal(err)
	}
	if replay, err := create(h.ctx, request()); err != nil || replay != original || calls != 1 {
		t.Fatal("receipt consulted missing allocator", err)
	}

	next := request()
	next.Key = "new-key"
	if result, err := create(h.ctx, next); err != command.ErrUnavailable || result != (command.Result{}) || calls != 2 {
		t.Fatal("new request initialized missing node", err)
	}

	if h.count(t, `SELECT count(*) FROM trading_review_snowflake_nodes`) != 0 || h.count(t, `SELECT count(*) FROM trading_idempotency`) != 1 || h.count(t, `SELECT count(*) FROM trading_accounts`) != 3 {
		t.Fatal("missing ID state caused new persisted effects")
	}
}
