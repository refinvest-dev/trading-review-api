package importcreate_test

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

var fixtureCSV = []byte("time,quantity\n2026-01-01,1\n")

func uploadFixture(t *testing.T, h *harness) (tradingrecord.LocalArtifactUploadOptions, importartifact.UploadCommand) {
	t.Helper()
	_, registration := h.artifactRegistrar(t)
	migration, err := os.ReadFile("../../../../../../migrations/tradingrecord/0001_raw_upload_candidates.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.pool.Exec(h.ctx, string(migration)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.pool.Exec(h.ctx, `
CREATE FUNCTION lock_trading_import_upload_member(target bigint, approved bigint) RETURNS boolean
LANGUAGE SQL VOLATILE SECURITY DEFINER SET search_path=pg_catalog,pg_temp
RETURN (SELECT CASE WHEN NOT allowed THEN false WHEN revision=approved THEN true ELSE NULL END
        FROM auth_member_access WHERE member_id=target AND target>0 AND approved>0 FOR SHARE);
REVOKE ALL ON FUNCTION lock_trading_import_upload_member(bigint,bigint) FROM PUBLIC;`); err != nil {
		t.Fatal("prepare isolated upload authority fixture:", err)
	}
	digest := sha256.Sum256(fixtureCSV)
	cmd := importartifact.UploadCommand{
		OwnerID: registration.Object.OwnerID, BookID: registration.Object.BookID, SessionID: registration.Object.SessionID,
		Key: "upload-1", Role: "TRADE_HISTORY", ContentType: "text/csv", ByteSize: int64(len(fixtureCSV)),
		SHA256: hex.EncodeToString(digest[:]), DialectCandidate: "AUTO",
	}

	block, err := aes.NewCipher(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	ciphertext, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	return tradingrecord.LocalArtifactUploadOptions{
		Root: t.TempDir(), MaxConcurrent: 1, CandidateTTL: time.Minute,
		NextID:         func(context.Context) (int64, error) { return h.ids.Add(1), nil },
		ObserveCleanup: func(error) { t.Error("unexpected upload cleanup failure") },
		WrapDEK: func(_ context.Context, id int64, dek []byte) (string, []byte, error) {
			nonce := make([]byte, ciphertext.NonceSize(), ciphertext.NonceSize()+len(dek)+ciphertext.Overhead())
			if _, err := rand.Read(nonce); err != nil {
				return "", nil, err
			}
			return "fixture-key", ciphertext.Seal(nonce, nonce, dek, strconv.AppendInt(nil, id, 10)), nil
		},
		UnwrapDEK: func(_ context.Context, id int64, version string, wrapped []byte) ([]byte, error) {
			if version != "fixture-key" || len(wrapped) != 60 {
				return nil, errors.New("unexpected fixture key descriptor")
			}
			return ciphertext.Open(nil, wrapped[:12], wrapped[12:], strconv.AppendInt(nil, id, 10))
		},
	}, cmd
}

func makeUploader(t *testing.T, pool *pgxpool.Pool, runner *database.Runner, options tradingrecord.LocalArtifactUploadOptions) importartifact.UploadCapabilities {
	t.Helper()
	record, err := tradingrecord.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	capabilities, err := record.NewLocalImportArtifactUploader(runner, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := capabilities.Close(); err != nil {
			t.Error(err)
		}
	})
	return capabilities
}

func TestLocalArtifactUploadAdoptsRIA1AndDiscardsRedundantObjects(t *testing.T) {
	h := admissionSetup(t)
	options, cmd := uploadFixture(t, h)
	capabilities := makeUploader(t, h.pool, h.runner, options)
	created, err := capabilities.Upload(h.ctx, cmd, 1, bytes.NewReader(fixtureCSV))
	if err != nil || !created.Created {
		t.Fatalf("upload did not register: %+v, %v", created, err)
	}

	var key, version string
	var id int64
	var wrapped []byte
	err = h.pool.QueryRow(h.ctx, `SELECT id,object_key,key_version,wrapped_dek FROM trading_source_artifacts`).Scan(&id, &key, &version, &wrapped)
	if err != nil {
		t.Fatal(err)
	}
	prefix := sha256.Sum256([]byte("RAW:" + cmd.SessionID + ":" + cmd.Role))
	if filepath.ToSlash(filepath.Dir(key)) != "objects/"+hex.EncodeToString(prefix[:]) {
		t.Fatal("Object was written outside its Core-compatible scope")
	}
	file, err := os.ReadFile(filepath.Join(options.Root, key))
	if err != nil {
		t.Fatal(err)
	}
	if len(file) != len(fixtureCSV)+32 || string(file[:4]) != "RIA1" || bytes.Contains(file, fixtureCSV) {
		t.Fatal("registered file did not use the RIA1 envelope")
	}
	dek, err := options.UnwrapDEK(h.ctx, id, version, wrapped)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(dek)
	block, err := aes.NewCipher(dek)
	if err != nil {
		t.Fatal(err)
	}
	ciphertext, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	csv, err := ciphertext.Open(nil, file[4:16], file[16:], strconv.AppendInt(nil, id, 10))
	if err != nil || !bytes.Equal(csv, fixtureCSV) {
		t.Fatal("stored file did not decrypt with the Core format")
	}

	for _, key := range []string{cmd.Key, "same-slot-different-key"} {
		cmd.Key = key
		replay, err := capabilities.Upload(h.ctx, cmd, 1, bytes.NewReader(fixtureCSV))
		if err != nil || replay.Created || replay.Artifact.ID != created.Artifact.ID {
			t.Fatalf("unexpected replay: %+v, %v", replay, err)
		}
	}
	assertObjectCount(t, options.Root, 1)
}

func TestLocalArtifactUploadDiscardsOnKnownFailureAndPreservesUnknown(t *testing.T) {
	h := admissionSetup(t)
	options, cmd := uploadFixture(t, h)
	capabilities := makeUploader(t, h.pool, h.runner, options)

	if _, err := capabilities.Upload(h.ctx, cmd, 1, bytes.NewReader(fixtureCSV[:len(fixtureCSV)-1])); !errors.Is(err, importartifact.ErrChecksum) {
		t.Fatalf("truncated source did not fail verification: %v", err)
	}
	assertObjectCount(t, options.Root, 0)
	if _, err := h.pool.Exec(h.ctx, `
ALTER TABLE trading_idempotency ADD CONSTRAINT reject_uploaded_artifact
    CHECK(operation_id<>'uploadTradingImportArtifact' OR resource_id IS NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := capabilities.Upload(h.ctx, cmd, 1, bytes.NewReader(fixtureCSV)); !errors.Is(err, importartifact.ErrUnavailable) {
		t.Fatalf("expected registration rollback: %v", err)
	}
	assertObjectCount(t, options.Root, 0)
	if _, err := h.pool.Exec(h.ctx, `ALTER TABLE trading_idempotency DROP CONSTRAINT reject_uploaded_artifact`); err != nil {
		t.Fatal(err)
	}

	var wire *postgres.CommitWire
	var fault atomic.Pointer[postgres.CommitFaultConn]
	var arm atomic.Bool
	config := h.pool.Config()
	config.ConnConfig.Tracer = importQueryStart(func(data pgx.TraceQueryStartData) {
		if data.SQL == "commit" && arm.Load() && fault.Load() == nil {
			fault.Store(wire.Arm(postgres.CommitResponseHidden, nil))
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
	wrap := options.WrapDEK
	options.WrapDEK = func(ctx context.Context, id int64, dek []byte) (string, []byte, error) {
		// Initial DB preflight has committed, and registration is the next transaction.
		arm.Store(true)
		return wrap(ctx, id, dek)
	}
	interrupted := makeUploader(t, wire.Pool, runner, options)
	if _, err := interrupted.Upload(h.ctx, cmd, 1, bytes.NewReader(fixtureCSV)); !errors.Is(err, importartifact.ErrOutcomeUnknown) ||
		fault.Load() == nil || fault.Load().Tag() != "COMMIT" {
		t.Fatalf("commit response loss did not leave an unknown outcome: %v", err)
	}
	assertObjectCount(t, options.Root, 1)
	assertNoRawCandidate(t, h)
	if n, err := capabilities.RecoverCandidates(h.ctx, 1); n != 0 || err != nil {
		t.Fatalf("committed adoption was visible to recovery: %d, %v", n, err)
	}

	replay, err := capabilities.Upload(h.ctx, cmd, 1, bytes.NewReader(fixtureCSV))
	if err != nil || replay.Created || replay.Artifact.ID == "" {
		t.Fatalf("could not recover the committed upload: %+v, %v", replay, err)
	}
	assertObjectCount(t, options.Root, 1)
}

func TestLocalArtifactUploadDiscardsIfBookDeletionWinsDuringPreparation(t *testing.T) {
	h := setupBookDeletionRace(t)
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
	capabilities := makeUploader(t, h.pool, h.runner, options)
	runDelete := h.bookDeleteRunner(t, nil)
	done := make(chan error, 1)
	go func() {
		_, err := capabilities.Upload(ctx, cmd, 1, bytes.NewReader(fixtureCSV))
		done <- err
	}()

	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("upload did not reach encrypted preparation: %v", err)
	case <-ctx.Done():
		t.Fatal("upload preparation timed out")
	}

	// Storage I/O holds no database transaction or parent lock.
	deleteCtx, stopDelete := context.WithTimeout(ctx, 5*time.Second)
	defer stopDelete()
	receipt, err := deletion.AdmitBook(deleteCtx, runDelete, deleteCommand(), 1, deleteRequestID)
	if err != nil || receipt.Affected.Artifacts != 0 {
		t.Fatalf("Book deletion could not finish while preparing an Object: %+v, %v", receipt, err)
	}
	close(release)
	if err := waitForDeletionRaceResult(t, ctx, done); !errors.Is(err, importartifact.ErrDeleted) {
		t.Fatalf("final DB registration did not observe deletion: %v", err)
	}
	assertObjectCount(t, options.Root, 0)
}

func TestBookDeletionRejectsReservationAfterUploadPreflight(t *testing.T) {
	h := setupBookDeletionRace(t)
	options, cmd := uploadFixture(t, h)
	ctx, cancel := context.WithCancel(h.ctx)
	defer cancel()

	ready, release := make(chan struct{}), make(chan struct{})
	nextID := options.NextID
	options.NextID = func(ctx context.Context) (int64, error) {
		close(ready)
		select {
		case <-release:
			return nextID(ctx)
		case <-ctx.Done():
			return 0, ctx.Err()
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
		t.Fatalf("preflight did not reach ID allocation: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	if _, err := deletion.AdmitBook(ctx, h.bookDeleteRunner(t, nil), deleteCommand(), 1, deleteRequestID); err != nil {
		t.Fatal("Book deletion did not commit:", err)
	}
	close(release)
	if err := waitForDeletionRaceResult(t, ctx, done); !errors.Is(err, importartifact.ErrDeleted) {
		t.Fatalf("stale preflight reserved a candidate: %v", err)
	}
	assertNoRawCandidate(t, h)
	assertObjectCount(t, options.Root, 0)
}

func assertObjectCount(t *testing.T, root string, want int) {
	t.Helper()
	objects, err := filepath.Glob(filepath.Join(root, "objects", "*", "*"))
	if err != nil || len(objects) != want {
		t.Fatalf("expected %d published Objects, found %d: %v", want, len(objects), err)
	}
	staging, err := os.ReadDir(filepath.Join(root, "go-upload-staging"))
	if err != nil || len(staging) != 0 {
		t.Fatalf("unexpected staged files after upload: %d, %v", len(staging), err)
	}
}
