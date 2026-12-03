package importcreate_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/tests/integration/internal/bookdeletionfixture"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

const deleteRequestID int64 = 9223372036854775805

type deletionResult struct {
	receipt bookdelete.Receipt
	err     error
}

func TestBookDeletionIncludesImportCommittedWhileItWaits(t *testing.T) {
	h := setupBookDeletionRace(t)
	ctx, cancel := context.WithCancel(h.ctx)
	defer cancel()

	// Pause the real Import transaction after INSERT, while its Account and Book locks are held.
	if _, err := h.pool.Exec(ctx, `
CREATE FUNCTION hold_import_insert() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(TG_RELID::bigint);
    RETURN NEW;
END $$;
CREATE TRIGGER hold_import_insert AFTER INSERT ON trading_import_sessions FOR EACH ROW EXECUTE FUNCTION hold_import_insert();`); err != nil {
		t.Fatal("install Import insert barrier:", err)
	}
	barrier, err := h.other.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		_ = barrier.Rollback(cleanup)
	}()

	var barrierPID int32
	err = barrier.QueryRow(ctx, `
SELECT pg_backend_pid() FROM pg_advisory_xact_lock('trading_import_sessions'::regclass::oid::bigint)`).Scan(&barrierPID)
	if err != nil {
		t.Fatal("hold Import insert barrier:", err)
	}
	admitImport := h.admission(t, nil)
	runDelete := h.bookDeleteRunner(t, nil)

	importDone := make(chan error, 1)
	go func() {
		_, err := admitImport(ctx, request(), 1)
		importDone <- err
	}()

	importPID := waitForBookScopeBlocker(t, ctx, h, barrierPID, importDone)
	deleteDone := make(chan deletionResult, 1)
	go func() {
		receipt, err := deletion.AdmitBook(ctx, runDelete, deleteCommand(), 1, deleteRequestID)
		deleteDone <- deletionResult{receipt, err}
	}()
	waitForBookScopeBlocker(t, ctx, h, importPID, nil)
	if err := barrier.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	deleted := waitForDeletionRaceResult(t, ctx, deleteDone)
	if deleted.err != nil || deleted.receipt.Affected.ImportSessions != 1 {
		t.Fatalf("deletion did not count the committed Import: %+v", deleted)
	}
	// Admission may commit before deletion while its independent response read sees the deletion.
	if err := waitForDeletionRaceResult(t, ctx, importDone); err != nil && !errors.Is(err, command.ErrDeleted) {
		t.Fatal("unexpected Import outcome:", err)
	}

	var saved bool
	err = h.pool.QueryRow(ctx, `
SELECT count(*)=1
FROM trading_deletion_session_tasks t
JOIN trading_import_sessions s ON s.id=t.session_id AND s.trading_book_id=t.book_id
JOIN trading_idempotency i ON i.owner_member_id=s.owner_member_id AND i.resource_id=s.id
WHERE t.request_id=$1 AND t.book_id=$2 AND i.operation_id='createTradingImportSession' AND i.request_key=$3`,
		deleteRequestID, bookID, request().Key).Scan(&saved)
	if err != nil || !saved {
		t.Fatalf("deletion workset did not retain the committed Import identity: %t, %v", saved, err)
	}
}

func TestImportWaitsForActualBookDeletionDecision(t *testing.T) {
	for _, tc := range []struct {
		name     string
		rollback bool
	}{
		{name: "commit blocks Import"},
		{name: "rollback allows Import", rollback: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := setupBookDeletionRace(t)
			ctx, cancel := context.WithCancel(h.ctx)
			defer cancel()

			ready := make(chan int32, 1)
			release := make(chan struct{})
			forcedFailure := errors.New("fixture Analysis intent failed")
			runDelete := h.bookDeleteRunner(t, func(ctx context.Context, scope *database.Scope) error {
				var pid int32
				if err := scope.Scan(ctx, h.pool, "SELECT pg_backend_pid()", nil, &pid); err != nil {
					return err
				}
				ready <- pid
				select {
				case <-release:
				case <-ctx.Done():
					return ctx.Err()
				}
				if tc.rollback {
					return forcedFailure
				}
				return nil
			})
			admitImport := h.admission(t, nil)
			deleteDone := make(chan deletionResult, 1)
			go func() {
				receipt, err := deletion.AdmitBook(ctx, runDelete, deleteCommand(), 1, deleteRequestID)
				deleteDone <- deletionResult{receipt, err}
			}()
			deletionPID := waitForDeletionRaceResult(t, ctx, ready)

			importDone := make(chan error, 1)
			go func() {
				_, err := admitImport(ctx, request(), 1)
				importDone <- err
			}()
			waitForBookScopeBlocker(t, ctx, h, deletionPID, importDone)
			close(release)

			deleted := waitForDeletionRaceResult(t, ctx, deleteDone)
			importErr := waitForDeletionRaceResult(t, ctx, importDone)
			if tc.rollback {
				if !errors.Is(deleted.err, forcedFailure) || deleted.receipt.ID != 0 || importErr != nil {
					t.Fatalf("Import did not pass after deletion rolled back: deletion=%+v, Import=%v", deleted, importErr)
				}
			} else {
				if deleted.err != nil || deleted.receipt.Affected.ImportSessions != 0 ||
					!errors.Is(importErr, command.ErrDeleted) {
					t.Fatalf("committed deletion did not block Import: deletion=%+v, Import=%v", deleted, importErr)
				}
			}

			wantSessions, wantDeletes := 0, 1
			if tc.rollback {
				wantSessions, wantDeletes = 1, 0
			}
			var exact bool
			err := h.pool.QueryRow(ctx, `
SELECT (SELECT count(*)=$1 FROM trading_import_sessions)
   AND (SELECT count(*)=$1 FROM trading_import_pin_origins)
   AND (SELECT count(*)=$1 FROM trading_idempotency WHERE operation_id='createTradingImportSession')
   AND (SELECT count(*)=$2 FROM trading_deletion_requests)
   AND (SELECT count(*)=$2 FROM trading_deletion_worksets)
   AND (SELECT count(*)=$2 FROM trading_deleted_resources)`, wantSessions, wantDeletes).Scan(&exact)
			if err != nil || !exact {
				t.Fatalf("race left unexpected durable state: %t, %v", exact, err)
			}
		})
	}
}

func setupBookDeletionRace(t *testing.T) *harness {
	t.Helper()
	h := admissionSetup(t)
	bookdeletionfixture.InstallRequests(t, h.ctx, h.pool)
	bookdeletionfixture.InstallAuthority(t, h.ctx, h.pool)
	bookdeletionfixture.InstallWorksets(t, h.ctx, h.pool)
	_, err := h.pool.Exec(h.ctx, `UPDATE auth_authority_callers SET book_delete_allowed=TRUE WHERE caller_id='core-api'`)
	if err != nil {
		t.Fatal(err)
	}

	return h
}

func deleteCommand() bookdelete.Command {
	cmd := request()
	return bookdelete.Command{OwnerID: cmd.OwnerID, BookID: cmd.BookID, Key: "delete-racing-import"}
}

func (h *harness) bookDeleteRunner(t *testing.T, afterRecord func(context.Context, *database.Scope) error) deletion.RunBookAdmission {
	t.Helper()
	record, err := tradingrecord.New(h.pool)
	if err != nil {
		t.Fatal(err)
	}

	return func(ctx context.Context, fn func(context.Context, deletion.BookParticipants) error) error {
		return h.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			analysis := bookdeletionfixture.CaptureRelated(h.pool, scope, "ANALYSIS")
			return fn(ctx, deletion.BookParticipants{
				Record:              record.BindBookDeletion(scope),
				CaptureReprocessing: bookdeletionfixture.CaptureRelated(h.pool, scope, "REPROCESSING"),
				CaptureAnalysis: func(ctx context.Context, cmd bookdelete.Command, target bookdelete.Target) (deletion.BookInventory, error) {
					inventory, err := analysis(ctx, cmd, target)
					if err != nil || afterRecord == nil {
						return inventory, err
					}
					persist := inventory.Persist
					inventory.Persist = func(ctx context.Context, receipt bookdelete.Receipt) error {
						if err := persist(ctx, receipt); err != nil {
							return err
						}
						return afterRecord(ctx, scope)
					}
					return inventory, nil
				},
			})
		})
	}
}

func waitForDeletionRaceResult[T any](t *testing.T, ctx context.Context, result <-chan T) T {
	t.Helper()
	select {
	case value := <-result:
		return value
	case <-ctx.Done():
		t.Fatal("deletion/Import contender did not finish")
		var zero T
		return zero
	}
}
