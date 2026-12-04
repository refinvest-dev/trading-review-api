package importcreate_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	adapter "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

func TestRawRecoveryUnlinksReservationBeforeLatePreparation(t *testing.T) {
	h := admissionSetup(t)
	options, cmd := uploadFixture(t, h)
	ctx, cancel := context.WithCancel(h.ctx)
	defer cancel()

	ready := make(chan struct{})
	release := make(chan struct{})
	wrap := options.WrapDEK
	options.WrapDEK = func(ctx context.Context, id int64, dek []byte) (string, []byte, error) {
		close(ready)
		select {
		case <-release:
			return wrap(ctx, id, dek)
		case <-ctx.Done():
			return "", nil, ctx.Err()
		}
	}
	uploader := makeUploader(t, h.pool, h.runner, options)
	done := make(chan error, 1)
	go func() {
		_, err := uploader.Upload(ctx, cmd, 1, bytes.NewReader(fixtureCSV))
		done <- err
	}()
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("upload did not reach preparation: %v", err)
	case <-ctx.Done():
		t.Fatal("upload preparation timed out")
	}

	var key string
	if err := h.pool.QueryRow(ctx, `SELECT object_key FROM trading_raw_upload_candidates`).Scan(&key); err != nil {
		t.Fatal("candidate was not committed before preparation:", err)
	}
	entries, err := os.ReadDir(filepath.Join(options.Root, "go-upload-staging"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("reservation missing: %d, %v", len(entries), err)
	}
	info, err := entries[0].Info()
	if err != nil || info.Size() != 0 {
		t.Fatal("expected an empty staging reservation before encryption")
	}
	if n, err := uploader.RecoverCandidates(ctx, 1); err != nil || n != 0 {
		t.Fatalf("recovery claimed a live upload: %d, %v", n, err)
	}

	expireRawCandidate(t, h)
	foreignRoot := options
	foreignRoot.Root = t.TempDir()
	bystander := makeUploader(t, h.pool, h.runner, foreignRoot)
	if n, err := bystander.RecoverCandidates(ctx, 1); err != nil || n != 0 {
		t.Fatalf("different storage root accessed the candidate: %d, %v", n, err)
	}

	reopened := makeUploader(t, h.pool, h.runner, options)
	if n, err := reopened.RecoverCandidates(ctx, 1); err != nil || n != 1 {
		t.Fatalf("reopened root did not recover the candidate: %d, %v", n, err)
	}
	close(release)
	if err := waitForDeletionRaceResult(t, ctx, done); !errors.Is(err, importartifact.ErrStorage) {
		t.Fatalf("late writer reopened a removed reservation: %v", err)
	}
	assertObjectCount(t, options.Root, 0)
	assertNoRawCandidate(t, h)
	if _, err := os.Stat(filepath.Join(options.Root, key)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expired Object was republished")
	}
}

func TestRawRecoveryResolvesCommitNotSentAndRetriesFileFailure(t *testing.T) {
	h := admissionSetup(t)
	options, cmd := uploadFixture(t, h)
	var wire *postgres.CommitWire
	var fault atomic.Pointer[postgres.CommitFaultConn]
	var arm atomic.Bool
	config := h.pool.Config()
	config.ConnConfig.Tracer = importQueryStart(func(data pgx.TraceQueryStartData) {
		if data.SQL == "commit" && arm.Load() && fault.Load() == nil {
			fault.Store(wire.Arm(postgres.CommitNotSent, nil))
		}
	})
	wire = postgres.OpenCommitWire(t, h.ctx, config)
	runner, err := database.NewRunner(wire.Pool, database.Options{
		CleanupTimeout: 3 * time.Second,
		ObserveCleanup: func(error) { t.Error("fault pool cleanup failed") },
	})
	if err != nil {
		t.Fatal(err)
	}
	faulty := options
	wrap := options.WrapDEK
	faulty.WrapDEK = func(ctx context.Context, id int64, dek []byte) (string, []byte, error) {
		arm.Store(true)
		return wrap(ctx, id, dek)
	}
	interrupted := makeUploader(t, wire.Pool, runner, faulty)
	if _, err := interrupted.Upload(h.ctx, cmd, 1, bytes.NewReader(fixtureCSV)); !errors.Is(err, importartifact.ErrOutcomeUnknown) ||
		fault.Load() == nil || !fault.Load().Triggered() {
		t.Fatalf("fault did not produce an unresolved upload: %v", err)
	}
	assertObjectCount(t, options.Root, 1)

	// Expire after the faulted transaction has released the candidate row.
	expireRawCandidate(t, h)
	var key string
	if err := h.pool.QueryRow(h.ctx, `SELECT object_key FROM trading_raw_upload_candidates`).Scan(&key); err != nil {
		t.Fatal(err)
	}
	leaf := filepath.Base(filepath.Dir(key)) + "-" + filepath.Base(key)
	blocker := filepath.Join(options.Root, "go-upload-staging", leaf)
	if err := os.Mkdir(blocker, 0o700); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(blocker, "block-unlink")
	if err := os.WriteFile(child, []byte{0}, 0o600); err != nil {
		t.Fatal(err)
	}
	reopened := makeUploader(t, h.pool, h.runner, options)
	if n, err := reopened.RecoverCandidates(h.ctx, 1); n != 0 || !errors.Is(err, importartifact.ErrUploadCleanup) {
		t.Fatalf("failed filesystem cleanup was marked complete: %d, %v", n, err)
	}
	var discard bool
	if err := h.pool.QueryRow(h.ctx, `SELECT discard FROM trading_raw_upload_candidates`).Scan(&discard); err != nil || !discard {
		t.Fatalf("discard decision did not survive filesystem failure: %t, %v", discard, err)
	}
	if _, err := os.Stat(filepath.Join(options.Root, key)); err != nil {
		t.Fatal("Object was removed before the publish source was fenced:", err)
	}
	if err := os.Remove(child); err != nil {
		t.Fatal(err)
	}
	if n, err := reopened.RecoverCandidates(h.ctx, 1); n != 1 || err != nil {
		t.Fatalf("could not finish recorded discard: %d, %v", n, err)
	}
	assertNoRawCandidate(t, h)
	assertObjectCount(t, options.Root, 0)

	if result, err := reopened.Upload(h.ctx, cmd, 1, bytes.NewReader(fixtureCSV)); err != nil || !result.Created {
		t.Fatalf("original key could not be retried after recovery: %+v, %v", result, err)
	}
	assertNoRawCandidate(t, h)
	assertObjectCount(t, options.Root, 1)
}

func TestRawRecoveryWaitsForRegistrationCandidateRow(t *testing.T) {
	h := admissionSetup(t)
	options, cmd := uploadFixture(t, h)
	ctx, cancel := context.WithCancel(h.ctx)
	defer cancel()

	var arm atomic.Bool
	ready := make(chan struct{}, 1)
	release := make(chan struct{})
	config := h.pool.Config()
	config.ConnConfig.Tracer = importQueryStart(func(data pgx.TraceQueryStartData) {
		if data.SQL == "commit" && arm.CompareAndSwap(true, false) {
			ready <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
	})
	wire := postgres.OpenCommitWire(t, ctx, config)
	var backend int32
	if err := wire.Pool.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&backend); err != nil {
		t.Fatal(err)
	}
	runner, err := database.NewRunner(wire.Pool, database.Options{
		CleanupTimeout: 3 * time.Second,
		ObserveCleanup: func(error) { t.Error("registration pool cleanup failed") },
	})
	if err != nil {
		t.Fatal(err)
	}
	wrap := options.WrapDEK
	options.WrapDEK = func(ctx context.Context, id int64, dek []byte) (string, []byte, error) {
		arm.Store(true)
		return wrap(ctx, id, dek)
	}
	uploader := makeUploader(t, wire.Pool, runner, options)
	uploaded := make(chan error, 1)
	go func() {
		_, err := uploader.Upload(ctx, cmd, 1, bytes.NewReader(fixtureCSV))
		uploaded <- err
	}()

	select {
	case <-ready:
	case err := <-uploaded:
		t.Fatalf("registration did not reach commit: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	var storageID, key string
	err = h.pool.QueryRow(ctx, `SELECT storage_id::text, object_key FROM trading_raw_upload_candidates`).Scan(&storageID, &key)
	if err != nil {
		t.Fatal("original pending row was not visible before commit:", err)
	}
	journal := adapter.NewRawUploadJournal(h.pool, h.runner, storageID, time.Minute)
	marked := make(chan error, 1)
	go func() {
		got, err := journal.MarkDiscard(ctx, key, false)
		if err == nil && got {
			err = errors.New("committed adoption was marked for discard")
		}
		marked <- err
	}()
	waitForBookScopeBlocker(t, ctx, h, backend, marked)
	close(release)
	if err := waitForDeletionRaceResult(t, ctx, uploaded); err != nil {
		t.Fatal("registration did not commit:", err)
	}
	if err := waitForDeletionRaceResult(t, ctx, marked); err != nil {
		t.Fatal(err)
	}
	assertObjectCount(t, options.Root, 1)
	assertNoRawCandidate(t, h)
}

func TestRawRecoveryPreservesUnexpectedReferencedObject(t *testing.T) {
	h := admissionSetup(t)
	options, cmd := uploadFixture(t, h)
	uploader := makeUploader(t, h.pool, h.runner, options)
	if result, err := uploader.Upload(h.ctx, cmd, 1, bytes.NewReader(fixtureCSV)); err != nil || !result.Created {
		t.Fatalf("could not create registered Object: %+v, %v", result, err)
	}
	rootID, err := os.ReadFile(filepath.Join(options.Root, "go-upload-storage-id"))
	if err != nil {
		t.Fatal(err)
	}

	// Model an inconsistent retained journal in a fixture schema.
	_, err = h.pool.Exec(h.ctx, `
INSERT INTO trading_raw_upload_candidates (storage_id,object_key,artifact_id,owner_member_id,trading_book_id,
    import_session_id,session_generation,expires_at)
SELECT $1, a.object_key, a.id, s.owner_member_id, s.trading_book_id, s.id, s.deletion_generation,
       statement_timestamp()-interval '1 second'
FROM trading_source_artifacts a JOIN trading_import_sessions s ON a.import_session_id=s.id`, string(rootID))
	if err != nil {
		t.Fatal(err)
	}
	if n, err := uploader.RecoverCandidates(h.ctx, 1); n != 0 || !errors.Is(err, importartifact.ErrIntegrity) {
		t.Fatalf("referenced Object was eligible for cleanup: %d, %v", n, err)
	}
	assertObjectCount(t, options.Root, 1)
}

func expireRawCandidate(t *testing.T, h *harness) {
	t.Helper()
	tag, err := h.pool.Exec(h.ctx, `
UPDATE trading_raw_upload_candidates SET expires_at=statement_timestamp()-interval '1 second'`)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("could not expire the one fixture candidate: %s, %v", tag, err)
	}
}

func assertNoRawCandidate(t *testing.T, h *harness) {
	t.Helper()
	var count int
	if err := h.pool.QueryRow(h.ctx, `SELECT count(*) FROM trading_raw_upload_candidates`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("candidate journal has %d pending records: %v", count, err)
	}
}
