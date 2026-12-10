package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/logging"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

const (
	workerStorageID = "00000000-0000-4000-8000-000000000010"
	otherStorageID  = "00000000-0000-4000-8000-000000000020"
)

func TestRawRecoveryWorkerMainPollsAndKeepsScope(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	db := postgres.Open(t)
	prepareRawRecoverySchema(t, db)
	root := rawRecoveryRoot(t)
	due := seedWorkerCandidate(t, db, root, workerStorageID, "00000000-0000-4000-8000-000000000001", 1, true)
	live := seedWorkerCandidate(t, db, root, workerStorageID, "00000000-0000-4000-8000-000000000002", 2, false)
	foreign := seedWorkerCandidate(t, db, root, otherStorageID, "00000000-0000-4000-8000-000000000003", 3, true)
	referenced := seedWorkerCandidate(t, db, root, workerStorageID, "00000000-0000-4000-8000-000000000004", 4, true)
	if _, err := db.Pool.Exec(ctx, `INSERT INTO trading_source_artifacts VALUES (4,$1)`, filepath.ToSlash(referenced.object)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `
UPDATE trading_raw_upload_candidates SET expires_at=statement_timestamp()-interval '1 hour' WHERE artifact_id=4`); err != nil {
		t.Fatal(err)
	}

	values := rawWorkerSettings(t, db, root)
	// Failure of the first candidate must not starve later batches even at limit one.
	values["TRADING_REVIEW_RAW_RECOVERY_BATCH_SIZE"] = "1"
	listening := make(chan string, 1)
	done := make(chan int, 1)
	go func() {
		defer close(done)
		done <- Main(ctx, config.Worker, workerLookup(values), workerListenerLog{listening})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(4 * time.Second):
			t.Error("Worker did not stop")
		}
	})
	address := ""
	select {
	case address = <-listening:
	case code := <-done:
		t.Fatalf("Worker failed to start: %d", code)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: time.Second}
	waitForWorker(t, ctx, func() bool {
		response, err := client.Get("http://" + address + "/readyz")
		if err != nil {
			return false
		}
		response.Body.Close()
		return response.StatusCode == http.StatusOK
	})
	assertWorkerFiles(t, root, due, false)
	assertWorkerFiles(t, root, live, true)
	assertWorkerFiles(t, root, foreign, true)

	// The next poll observes the Book tombstone while its candidate is unexpired.
	_, err := db.Pool.Exec(ctx, `
INSERT INTO trading_deleted_resources VALUES (1,'TRADING_BOOK',2)`)
	if err != nil {
		t.Fatal(err)
	}
	waitForWorker(t, ctx, func() bool {
		var count int
		err := db.Pool.QueryRow(ctx, "SELECT count(*) FROM trading_raw_upload_candidates").Scan(&count)
		return err == nil && count == 2
	})
	assertWorkerFiles(t, root, live, false)
	assertWorkerFiles(t, root, foreign, true)
	assertWorkerFiles(t, root, referenced, true)
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("Worker returned %d during a clean shutdown", code)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("Worker did not join on shutdown")
	}
}

func TestRawRecoveryWorkerRejectsUnpreparedDependencies(t *testing.T) {
	db := postgres.Open(t)
	root := rawRecoveryRoot(t)
	load := func() config.Config {
		t.Helper()
		cfg, err := config.Load(config.Worker, workerLookup(rawWorkerSettings(t, db, root)))
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	logger := logging.New(io.Discard, slog.LevelInfo, config.Worker)
	cfg := load()
	if r, err := open(testStartup(t), cfg, logger); err == nil {
		r.closeResources()
		t.Fatal("Worker prepared without candidate DDL")
	}
	prepareRawRecoverySchema(t, db)
	cfg.RawRecovery.StorageID = otherStorageID
	if r, err := open(testStartup(t), cfg, logger); err == nil {
		r.closeResources()
		t.Fatal("Worker prepared with a different root identity")
	}
	if _, err := os.Stat(filepath.Join(root, "go-upload-storage-id")); err != nil {
		t.Fatal(err)
	}

	cfg = load()
	dsn, err := url.Parse(cfg.DatabaseURL)
	if err != nil {
		t.Fatal("invalid fixture DSN")
	}
	query := dsn.Query()
	query.Set("default_transaction_read_only", "on")
	dsn.RawQuery = query.Encode()
	cfg.DatabaseURL = dsn.String()
	if r, err := open(testStartup(t), cfg, logger); err == nil {
		r.closeResources()
		t.Fatal("read-only database allowed cleanup preparation")
	}

	// Startup does not initialize or recover data in a prepared root.
	cfg = load()
	key := seedWorkerCandidate(t, db, root, workerStorageID, "00000000-0000-4000-8000-000000000005", 5, true)
	r, err := open(testStartup(t), cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	assertWorkerFiles(t, root, key, true)
	r.closeResources()
	assertWorkerFiles(t, root, key, true)
}

func TestRawRecoveryLoopRechecksAfterBatchDeadline(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	attempts := 0
	second := make(chan struct{})
	worker := &rawRecoveryWorker{
		settings: config.RawRecovery{BatchSize: 3, BatchTimeout: 20 * time.Millisecond, Interval: 10 * time.Millisecond},
		recover: func(batch context.Context, limit int) (int, error) {
			attempts++
			if limit != 3 {
				t.Errorf("unexpected recovery batch size: %d", limit)
			}
			if attempts == 1 {
				<-batch.Done()
				return 0, batch.Err()
			}
			if attempts == 2 {
				close(second)
			}
			return 0, nil
		},
	}
	done := worker.start(ctx, logging.New(io.Discard, slog.LevelInfo, config.Worker))
	select {
	case <-second:
	case <-time.After(2 * time.Second):
		t.Fatal("recovery did not continue after deadline")
	}
	wait, stop := context.WithTimeout(ctx, time.Second)
	defer stop()
	waitForWorker(t, wait, worker.ready.Load)
	cancel()
	if err := joinRawRecovery(done, time.Second); err != nil || worker.ready.Load() {
		t.Fatalf("recovery did not drain: %v", err)
	}
}

func TestRawRecoveryRuntimeClosesAfterActiveBatchJoins(t *testing.T) {
	cfg := runtimeConfig(t, config.Worker)
	logger := logging.New(io.Discard, slog.LevelInfo, cfg.Role)
	r, err := open(testStartup(t), cfg, logger)
	if err != nil {
		t.Fatal(err)
	}

	active := make(chan struct{})
	draining := make(chan struct{})
	release := make(chan struct{})
	filesClosed := make(chan struct{})
	r.rawRecovery = &rawRecoveryWorker{
		settings: config.RawRecovery{BatchSize: 1, BatchTimeout: time.Minute, Interval: time.Minute},
		recover: func(ctx context.Context, _ int) (int, error) {
			close(active)
			<-ctx.Done()
			close(draining)
			<-release
			return 0, ctx.Err()
		},
		close: func() error {
			close(filesClosed)
			return nil
		},
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		r.closeResources()
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- r.serve(ctx, listener); close(done) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-release:
		default:
			close(release)
		}
		select {
		case <-done:
		case <-time.After(4 * time.Second):
			t.Error("runtime failed to return")
		}
	})
	select {
	case <-active:
	case <-time.After(2 * time.Second):
		t.Fatal("recovery batch did not start")
	}
	cancel()
	select {
	case <-draining:
	case <-time.After(2 * time.Second):
		t.Fatal("active batch did not receive shutdown cancellation")
	}
	select {
	case <-filesClosed:
		t.Fatal("storage closed before recovery joined")
	default:
	}
	if r.pool.Stat().TotalConns() == 0 {
		t.Fatal("DB pool closed before recovery joined")
	}

	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("runtime did not join the released batch")
	}
	select {
	case <-filesClosed:
	default:
		t.Fatal("runtime returned before closing storage")
	}
	if r.pool.Stat().TotalConns() != 0 {
		t.Fatal("runtime returned before closing the pool")
	}
}

func TestRawRecoveryJoinReportsWorkStillUsingResources(t *testing.T) {
	done := make(chan struct{})
	if err := joinRawRecovery(done, 10*time.Millisecond); !errors.Is(err, errRawRecoveryUndrained) {
		t.Fatalf("inactive join boundary: %v", err)
	}
	close(done)
	if err := joinRawRecovery(done, time.Second); err != nil {
		t.Fatal(err)
	}
}

type workerListenerLog struct{ listening chan<- string }

func (log workerListenerLog) Write(message []byte) (int, error) {
	var event struct{ Msg, Address string }
	if json.Unmarshal(message, &event) == nil && event.Msg == "listening" {
		log.listening <- event.Address
	}
	return len(message), nil
}

func prepareRawRecoverySchema(t *testing.T, db postgres.Database) {
	t.Helper()
	ddl, err := os.ReadFile("../../migrations/tradingrecord/0001_raw_upload_candidates.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Pool.Exec(t.Context(), string(ddl)+`
CREATE TABLE trading_source_artifacts (id bigint PRIMARY KEY,object_key varchar(160) UNIQUE);
CREATE TABLE trading_deleted_resources (owner_member_id bigint, target_type varchar(30), target_id bigint,
    PRIMARY KEY(owner_member_id,target_type,target_id))`)
	if err != nil {
		t.Fatal("recovery fixture schema:", err)
	}
}

func rawRecoveryRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, subdir := range []string{"objects", "go-upload-staging", "go-upload-discard", "go-upload-locks"} {
		if err := os.Mkdir(filepath.Join(root, subdir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "go-upload-storage-id"), []byte(workerStorageID), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

type workerCandidate struct{ stage, object string }

func seedWorkerCandidate(t *testing.T, db postgres.Database, root, storageID, id string, artifact int64, expired bool) workerCandidate {
	t.Helper()
	scope := strings.Repeat("a", 64)
	key := "objects/" + scope + "/" + id
	if err := os.MkdirAll(filepath.Join(root, "objects", scope), 0o700); err != nil {
		t.Fatal(err)
	}
	names := workerCandidate{stage: filepath.Join("go-upload-staging", scope+"-"+id), object: filepath.FromSlash(key)}
	for _, name := range []string{names.stage, names.object} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("fixture-ciphertext"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_, err := db.Pool.Exec(t.Context(), `
INSERT INTO trading_raw_upload_candidates (storage_id,object_key,artifact_id,owner_member_id,trading_book_id,
    import_session_id,session_generation,expires_at)
VALUES ($1,$2,$3,1,2,3,0,statement_timestamp()+CASE WHEN $4 THEN interval '-1s' ELSE interval '1 hour' END)`,
		storageID, key, artifact, expired)
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func assertWorkerFiles(t *testing.T, root string, candidate workerCandidate, present bool) {
	t.Helper()
	for _, file := range []string{candidate.stage, candidate.object} {
		_, err := os.Stat(filepath.Join(root, file))
		if (present && err != nil) || (!present && !errors.Is(err, os.ErrNotExist)) {
			t.Fatalf("unexpected file state (wanted present=%t): %v", present, err)
		}
	}
}

func rawWorkerSettings(t *testing.T, db postgres.Database, root string) map[string]string {
	t.Helper()
	dsn, err := url.Parse(db.Pool.Config().ConnString())
	if err != nil {
		t.Fatal("invalid fixture DSN")
	}
	query := dsn.Query()
	query.Set("search_path", db.Pool.Config().ConnConfig.RuntimeParams["search_path"])
	dsn.RawQuery = query.Encode()

	return map[string]string{
		"TRADING_REVIEW_DATABASE_URL":            dsn.String(),
		"TRADING_REVIEW_WORKER_MODE":             "raw-upload-recovery",
		"TRADING_REVIEW_RAW_RECOVERY_ROOT":       root,
		"TRADING_REVIEW_RAW_RECOVERY_STORAGE_ID": workerStorageID,
		"TRADING_REVIEW_WORKER_ADDR":             "127.0.0.1:0",
		"TRADING_REVIEW_RAW_RECOVERY_INTERVAL":   "20ms",
	}
}

func workerLookup(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) { value, ok := values[key]; return value, ok }
}

func waitForWorker(t *testing.T, ctx context.Context, condition func() bool) {
	t.Helper()
	timer := time.NewTicker(10 * time.Millisecond)
	defer timer.Stop()
	for !condition() {
		select {
		case <-ctx.Done():
			t.Fatal("Worker condition did not become true:", ctx.Err())
		case <-timer.C:
		}
	}
}
