package importcreate_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
)

func TestConcurrentSameKeyPublishesOneSession(t *testing.T) {
	h := setup(t)
	create := h.creator(t, nil)
	start := make(chan struct{})
	results := make(chan command.Result, 8)
	errs := make(chan error, 8)
	var workers sync.WaitGroup

	for i := 0; i < 8; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()

			<-start
			r, err := create(h.ctx, request())
			results <- r
			errs <- err
		}()
	}

	close(start)
	workers.Wait()
	close(results)
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	var id string

	for r := range results {
		if id == "" {
			id = r.SessionID
		}
		if r.SessionID == "" || r.SessionID != id {
			t.Fatal("duplicate or missing session")
		}
	}

	if count(t, h, "trading_import_sessions") != 1 || count(t, h, "trading_idempotency") != 1 {
		t.Fatal("same key published duplicates")
	}
}

func TestDifferentOwnedBookUsesSameRequestNamespace(t *testing.T) {
	h := setup(t)
	create := h.creator(t, nil)
	_, err := h.pool.Exec(
		h.ctx,
		`INSERT INTO trading_books(id,account_id,owner_member_id,venue,display_name,product_family,position_mode,settlement_asset,review_timezone,status,created_at,updated_at)
SELECT 500,account_id,owner_member_id,venue,display_name,product_family,position_mode,settlement_asset,review_timezone,status,created_at,updated_at FROM trading_books WHERE id=$1`,
		bookID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := create(h.ctx, request()); err != nil {
		t.Fatal(err)
	}

	cmd := request()
	cmd.BookID = "500"
	if _, err := create(h.ctx, cmd); !errors.Is(err, command.ErrConflict) {
		t.Fatal("parent-specific namespace or wrong conflict", err)
	}

	if count(t, h, "trading_import_sessions") != 1 {
		t.Fatal("same namespace admitted two Books")
	}
}

func TestParentDeleteWaitsForCreationAndBlocksReplay(t *testing.T) {
	h := setup(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()

	s := h.application(t, func() error {
		close(entered)

		select {
		case <-release:
			return nil
		case <-h.ctx.Done():
			return h.ctx.Err()
		}
	}, nil)
	created := make(chan error, 1)
	createDone := make(chan struct{})
	go func() {
		defer close(createDone)

		_, err := s.Execute(h.ctx, request())
		created <- err
	}()

	defer func() {
		unblock()

		select {
		case <-createDone:
		case <-time.After(5 * time.Second):
			t.Error("creation worker did not join")
		}
	}()

	select {
	case <-entered:
	case <-h.ctx.Done():
		t.Fatal("creation checkpoint not reached")
	}

	tx, err := h.other.Begin(h.ctx)
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		_ = tx.Rollback(cleanup)
	}()

	var pid int32
	if err := tx.QueryRow(h.ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}

	deleted := make(chan error, 1)
	deleteDone := make(chan struct{})
	go func() {
		defer close(deleteDone)

		if _, err := tx.Exec(h.ctx, `SELECT id FROM trading_accounts WHERE id=9223372036854775806 FOR UPDATE`); err != nil {
			deleted <- err
			return
		}

		if _, err := tx.Exec(h.ctx, `UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1 WHERE id=9223372036854775806`); err != nil {
			deleted <- err
			return
		}

		deleted <- tx.Commit(h.ctx)
	}()
	defer func() {
		unblock()

		for _, done := range []<-chan struct{}{createDone, deleteDone} {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Error("worker did not join")
			}
		}

		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		_ = tx.Rollback(cleanup)
	}()

	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()

	for {
		var blocked bool
		if err := h.pool.QueryRow(h.ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE pid=$1 AND wait_event_type='Lock')`, pid).Scan(&blocked); err != nil {
			t.Fatal(err)
		}

		if blocked {
			break
		}

		select {
		case <-poll.C:
		case <-h.ctx.Done():
			t.Fatal("delete did not wait for parent lock")
		}
	}

	unblock()
	if err := <-created; err != nil {
		t.Fatal(err)
	}

	if err := <-deleted; err != nil {
		t.Fatal(err)
	}

	if count(t, h, "trading_import_sessions") != 1 {
		t.Fatal("creation did not commit before delete")
	}

	if _, err := h.creator(t, nil)(h.ctx, request()); !errors.Is(err, command.ErrDeleted) {
		t.Fatal("delete commit did not block replay", err)
	}
}

func TestPreflightLoserUsesCommittedWinnerPins(t *testing.T) {
	h := setup(t)
	ctx, cancel := context.WithCancel(h.ctx)
	defer cancel()

	selected := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	results := make(chan command.Result, 1)
	errs := make(chan error, 1)
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	loser := h.creator(t, func(o *tradingrecord.ImportCreationOptions) {
		o.ResolvePins = func(ctx context.Context, _ *string) (tradingrecord.ImportPinProfile, error) {
			close(selected)

			select {
			case <-release:
				return profile("OTHER_APPROVED_POLICY"), nil
			case <-ctx.Done():
				return tradingrecord.ImportPinProfile{}, ctx.Err()
			}
		}
	})
	go func() {
		defer close(done)

		result, err := loser(ctx, request())
		results <- result
		errs <- err
	}()
	defer func() {
		unblock()
		cancel()

		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("losing creator did not join")
		}
	}()

	select {
	case <-selected:
	case <-ctx.Done():
		t.Fatal("loser preflight did not reach provider")
	}

	winner, err := h.creator(t, nil)(ctx, request())
	if err != nil {
		t.Fatal(err)
	}

	unblock()

	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("loser did not finish")
	}

	if err := <-errs; err != nil {
		t.Fatal(err)
	}

	if result := <-results; result != winner {
		t.Fatal("loser did not recover winner receipt")
	}

	var policy, raw string
	if err := h.pool.QueryRow(ctx, `SELECT data_policy_version,version_set_json FROM trading_import_sessions`).Scan(&policy, &raw); err != nil {
		t.Fatal(err)
	}

	if policy != "TRADING_DATA_POLICY_V1" ||
		raw != profile("TRADING_DATA_POLICY_V1").VersionSetJSON ||
		count(t, h, "trading_import_sessions") != 1 ||
		count(t, h, "trading_idempotency") != 1 {
		t.Fatal("loser replaced winner pins or created duplicate")
	}
}
