package importcreate_test

import (
	"context"
	"errors"
	"testing"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	adapter "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing"
	app "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func TestReplayOnlyProbeWaitsForActualNamespaceAndStopsAtBudget(t *testing.T) {
	h := setup(t)
	// A separate runner records expected cleanup fallout after a timed-out query.
	cleanup := make(chan error, 1)
	runner, err := database.NewRunner(h.pool, database.Options{
		CleanupTimeout: 3 * time.Second,
		ObserveCleanup: func(err error) { cleanup <- err },
	})
	if err != nil {
		t.Fatal(err)
	}

	held := make(chan struct{})
	release := make(chan struct{})
	blockerDone := make(chan error, 1)
	probePID := make(chan int32, 1)
	var blockerPID int32
	calls := 0
	run := func(ctx context.Context, fn func(context.Context, persistence.ImportCreationStore) error) error {
		calls++
		return runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			if calls == 2 {
				var pid int32
				if err := scope.Scan(ctx, h.pool, "SELECT pg_backend_pid()", nil, &pid); err != nil {
					return err
				}
				probePID <- pid
			}
			return fn(ctx, adapter.New(h.pool, scope))
		})
	}
	started := false
	defer func() {
		close(release)
		if started {
			select {
			case err := <-blockerDone:
				if !errors.Is(err, persistence.ErrNoCreationReceipt) {
					t.Errorf("blocker cleanup: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Error("namespace holder did not join")
			}
		}
	}()
	service, err := app.New(run,
		func(ctx context.Context, _ *string) (pinport.PreparedSelection, error) {
			started = true
			go func() {
				blockerDone <- h.runner.Run(h.ctx, func(ctx context.Context, scope *database.Scope) error {
					if err := scope.Scan(ctx, h.pool, "SELECT pg_backend_pid()", nil, &blockerPID); err != nil {
						return err
					}
					if _, err := adapter.New(h.pool, scope).AcquireFence(ctx, account.OwnerID(owner), request().Key); err != nil {
						return err
					}
					close(held)
					select {
					case <-release:
						return persistence.ErrNoCreationReceipt
					case <-ctx.Done():
						return ctx.Err()
					}
				})
			}()
			select {
			case <-held:
				return pinport.PreparedSelection{}, command.ErrVersionUnavailable
			case <-ctx.Done():
				return pinport.PreparedSelection{}, ctx.Err()
			}
		},
		func(context.Context) (importing.ID, error) { t.Error("replay-only allocated ID"); return 0, nil },
		func() time.Time { return instant },
		func(context.Context, account.OwnerID) error { return nil },
		2*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		r, err := service.Execute(h.ctx, request())
		if r.SessionID != "" {
			result <- errors.New("probe exposed a result")
			return
		}
		result <- err
	}()
	defer func() {
		select {
		case <-result:
		case <-time.After(5 * time.Second):
			t.Error("probe did not join")
		}
	}()
	var pid int32
	select {
	case pid = <-probePID:
	case <-h.ctx.Done():
		t.Fatal("probe never started")
	}
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		var blocked bool
		if err := h.other.QueryRow(h.ctx, `SELECT $2::integer=ANY(pg_blocking_pids($1))`, pid, blockerPID).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case <-tick.C:
		case err := <-result:
			result <- err
			t.Fatalf("probe ended before actual wait: %v", err)
		case <-h.ctx.Done():
			t.Fatal("probe did not wait on namespace")
		}
	}
	select {
	case err := <-result:
		result <- err // joined result remains available to the deferred drain.
		if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, command.ErrVersionUnavailable) || calls != 2 {
			t.Fatalf("bounded probe was absence/retry: %v; calls=%d", err, calls)
		}
		if errors.Is(err, database.ErrRollbackCleanup) && len(cleanup) != 1 {
			t.Fatal("cleanup failure was hidden")
		}
	case <-h.ctx.Done():
		t.Fatal("probe exceeded its budget")
	}
	if count(t, h, "trading_import_sessions") != 0 || count(t, h, "trading_import_pin_origins") != 0 || count(t, h, "trading_import_pin_artifacts") != 0 {
		t.Fatal("timed-out replay probe admitted data")
	}
}
