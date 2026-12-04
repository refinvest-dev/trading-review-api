package importcreate_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

func (h *harness) artifactRegistrar(t *testing.T) (importartifact.Register, importartifact.Command) {
	t.Helper()
	// Extend the read fixture with the V2 columns and unique Object reference used by registration.
	_, err := h.pool.Exec(h.ctx, `
ALTER TABLE trading_source_artifacts ADD COLUMN upload_status text NOT NULL CHECK(upload_status='UPLOADED'),
    ADD UNIQUE(object_key),
    ADD CHECK ((retention_status='DELETED' AND object_key IS NULL AND wrapped_dek IS NULL)
               OR (retention_status<>'DELETED' AND object_key IS NOT NULL AND wrapped_dek IS NOT NULL))`)
	if err != nil {
		t.Fatal("prepare V2 Artifact fixture:", err)
	}

	session, err := h.admission(t, nil)(h.ctx, request(), 1)
	if err != nil {
		t.Fatal("create import:", err)
	}
	m, err := tradingrecord.New(h.pool)
	if err != nil {
		t.Fatal(err)
	}
	register, err := m.NewImportArtifactRegistrar(h.runner)
	if err != nil {
		t.Fatal(err)
	}

	return register, importartifact.Command{
		Key: "artifact-one",
		Object: importartifact.VerifiedObject{
			OwnerID: request().OwnerID, BookID: session.TradingBookID, SessionID: session.ID,
			ArtifactID: 801, Role: "TRADE_HISTORY", ContentType: "text/csv", ByteSize: 10,
			SHA256: strings.Repeat("a", 64), DialectCandidate: "AUTO",
			ObjectKey: "fixture-raw-801", KeyVersion: "k1", WrappedDEK: []byte{1, 2, 3},
		},
	}
}

func TestRegisterImportArtifactPreservesCoreIdentityAndSlot(t *testing.T) {
	h := admissionSetup(t)
	register, cmd := h.artifactRegistrar(t)
	created, err := register(h.ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	view := created.Artifact
	if !created.Created || view.ID != "801" || view.ImportSessionID != cmd.Object.SessionID ||
		view.Filename != nil || !view.RawReparseAvailable || view.RawExpiresAt.Sub(view.UploadedAt) != 24*time.Hour {
		t.Fatalf("unexpected created artifact: %+v", created)
	}

	retry := cmd
	retry.Object.ArtifactID, retry.Object.ObjectKey = 802, "unused-retry-copy"
	replayed, err := register(h.ctx, retry)
	if err != nil || replayed.Created || !reflect.DeepEqual(replayed.Artifact, view) {
		t.Fatalf("same-key replay: %+v, %v", replayed, err)
	}

	retry.Key = "same-slot-different-metadata"
	retry.Object.ContentType = "application/vnd.ms-excel"
	aliased, err := register(h.ctx, retry)
	if err != nil || aliased.Created || !reflect.DeepEqual(aliased.Artifact, view) {
		t.Fatalf("same-role/hash alias: %+v, %v", aliased, err)
	}

	retry.Object.DialectCandidate = "BINANCE_USDS_TRADE_HISTORY_V1"
	if _, err := register(h.ctx, retry); !errors.Is(err, importartifact.ErrPayloadConflict) {
		t.Fatalf("changed payload replayed: %v", err)
	}
	retry.Key, retry.Object.SHA256 = "different-content", strings.Repeat("b", 64)
	if _, err := register(h.ctx, retry); !errors.Is(err, importartifact.ErrRoleConflict) {
		t.Fatalf("occupied slot was replaced: %v", err)
	}

	var exact bool
	err = h.pool.QueryRow(h.ctx, `
SELECT (SELECT count(*)=1 AND min(object_key)='fixture-raw-801' AND min(content_type)='text/csv'
            AND bool_and(wrapped_dek=decode('010203','hex') AND key_version='k1') FROM trading_source_artifacts)
   AND (SELECT status='RECEIVED' AND version=1 FROM trading_import_sessions)
   AND (SELECT count(*)=2 AND bool_and(resource_id=801) FROM trading_idempotency WHERE operation_id='uploadTradingImportArtifact')
   AND (SELECT payload_fingerprint=$1 FROM trading_idempotency WHERE operation_id='uploadTradingImportArtifact' AND request_key=$2)`,
		"8e813e3b0077d017c6cb3c5819e3e32997ba1236bd2a0f458906c026836440ca", cmd.Key).Scan(&exact)
	if err != nil || !exact {
		t.Fatalf("registration changed original bytes, state or fingerprint: %v, %v", exact, err)
	}

	retry.Key, retry.Object.Role = "position-artifact", "POSITION_HISTORY"
	retry.Object.DialectCandidate = "BINANCE_USDS_POSITION_HISTORY_V1"
	retry.Object.SHA256 = strings.Repeat("a", 64)
	if result, err := register(h.ctx, retry); err != nil || !result.Created || result.Artifact.Role != "POSITION_HISTORY" {
		t.Fatalf("second slot registration failed: %+v, %v", result, err)
	}
	var status string
	if err := h.pool.QueryRow(h.ctx, `SELECT status FROM trading_import_sessions`).Scan(&status); err != nil || status != "RECEIVED" {
		t.Fatalf("filling both slots changed Session lifecycle: %s, %v", status, err)
	}
}

func TestRegisterImportArtifactChecksCurrentScopeAndRollsBackClaim(t *testing.T) {
	h := admissionSetup(t)
	register, cmd := h.artifactRegistrar(t)
	foreign := cmd
	foreign.Object.OwnerID = "9007199254740994"
	if _, err := register(h.ctx, foreign); !errors.Is(err, importartifact.ErrNotFound) {
		t.Fatalf("foreign owner reached registration: %v", err)
	}

	sql := func(query string) {
		t.Helper()
		if _, err := h.pool.Exec(h.ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	sql(`UPDATE trading_import_sessions SET deletion_generation=1`)
	if _, err := register(h.ctx, cmd); !errors.Is(err, importartifact.ErrScopeChanged) {
		t.Fatalf("older verified Object was admitted: %v", err)
	}

	cmd.Object.SessionGeneration = 1
	sql(`UPDATE trading_import_sessions SET status='VALIDATING'`)
	if _, err := register(h.ctx, cmd); !errors.Is(err, importartifact.ErrStateConflict) {
		t.Fatalf("validating Session accepted an artifact: %v", err)
	}

	sql(`UPDATE trading_import_sessions SET status='RECEIVED';
ALTER TABLE trading_idempotency ADD CONSTRAINT reject_registration
    CHECK (operation_id<>'uploadTradingImportArtifact' OR resource_id IS NULL)`)
	if _, err := register(h.ctx, cmd); !errors.Is(err, importartifact.ErrUnavailable) {
		t.Fatalf("expected failure completing the mapping: %v", err)
	}
	var clean bool
	err := h.pool.QueryRow(h.ctx, `
SELECT NOT EXISTS(SELECT 1 FROM trading_source_artifacts)
   AND NOT EXISTS(SELECT 1 FROM trading_idempotency WHERE operation_id='uploadTradingImportArtifact')
   AND (SELECT version=0 FROM trading_import_sessions)`).Scan(&clean)
	if err != nil || !clean {
		t.Fatalf("failed registration left partial state: %t, %v", clean, err)
	}

	sql(`ALTER TABLE trading_idempotency DROP CONSTRAINT reject_registration`)
	if result, err := register(h.ctx, cmd); err != nil || !result.Created {
		t.Fatalf("retry of aborted key failed: %+v, %v", result, err)
	}
}

func TestArtifactRegistrationRecoversLostCommitResponseWithSameKey(t *testing.T) {
	h := admissionSetup(t)
	register, cmd := h.artifactRegistrar(t)

	var wire *postgres.CommitWire
	var fault atomic.Pointer[postgres.CommitFaultConn]
	config := h.pool.Config()
	config.ConnConfig.Tracer = importQueryStart(func(data pgx.TraceQueryStartData) {
		if data.SQL == "commit" && fault.Load() == nil {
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
	m, err := tradingrecord.New(wire.Pool)
	if err != nil {
		t.Fatal(err)
	}
	interrupted, err := m.NewImportArtifactRegistrar(runner)
	if err != nil {
		t.Fatal(err)
	}

	result, err := interrupted(h.ctx, cmd)
	if !errors.Is(err, importartifact.ErrOutcomeUnknown) || result.Artifact.ID != "" ||
		fault.Load() == nil || fault.Load().Tag() != "COMMIT" {
		t.Fatalf("lost commit was not reported as uncertain: %+v, %v", result, err)
	}
	result, err = register(h.ctx, cmd)
	if err != nil || result.Created || result.Artifact.ID != "801" {
		t.Fatalf("same key did not recover the adopted Object: %+v, %v", result, err)
	}
	var adoptedOnce bool
	err = h.pool.QueryRow(h.ctx, `
SELECT (SELECT count(*)=1 AND min(object_key)=$1 FROM trading_source_artifacts)
   AND (SELECT count(*)=1 FROM trading_idempotency WHERE operation_id='uploadTradingImportArtifact')`,
		cmd.Object.ObjectKey).Scan(&adoptedOnce)
	if err != nil || !adoptedOnce {
		t.Fatalf("unknown outcome caused a duplicate adoption: %t, %v", adoptedOnce, err)
	}
}

func TestArtifactRegistrationPreservesRetainedReceiptAfterRawDeletion(t *testing.T) {
	h := admissionSetup(t)
	register, cmd := h.artifactRegistrar(t)
	if _, err := register(h.ctx, cmd); err != nil {
		t.Fatal(err)
	}
	_, err := h.pool.Exec(h.ctx, `
UPDATE trading_import_sessions SET deletion_generation=1;
UPDATE trading_source_artifacts SET retention_status='DELETED', object_key=NULL, wrapped_dek=NULL, key_version=NULL,
    deleted_at=statement_timestamp()`)
	if err != nil {
		t.Fatal(err)
	}

	cmd.Object.SessionGeneration = 1
	result, err := register(h.ctx, cmd)
	if err != nil || result.Created || result.Artifact.ID != "801" || result.Artifact.RawReparseAvailable ||
		result.Artifact.RetentionStatus != "DELETED" || result.Artifact.DeletedAt == nil {
		t.Fatalf("same-key replay did not preserve retained metadata: %+v, %v", result, err)
	}
	cmd.Key = "new-key"
	if _, err := register(h.ctx, cmd); !errors.Is(err, importartifact.ErrArtifactDeleted) {
		t.Fatalf("new key revived the removed slot: %v", err)
	}

	if _, err := h.pool.Exec(h.ctx, `DELETE FROM trading_source_artifacts WHERE id=801`); err != nil {
		t.Fatal(err)
	}
	cmd.Key = "artifact-one"
	if _, err := register(h.ctx, cmd); !errors.Is(err, importartifact.ErrDeleted) {
		t.Fatalf("known key without its Artifact returned the wrong deletion status: %v", err)
	}
}

func TestBookDeletionCapturesCommittedArtifactRegistration(t *testing.T) {
	h := setupBookDeletionRace(t)
	ctx, cancel := context.WithCancel(h.ctx)
	defer cancel()
	register, cmd := h.artifactRegistrar(t)
	runDelete := h.bookDeleteRunner(t, nil)

	_, err := h.pool.Exec(ctx, `
CREATE FUNCTION hold_artifact_insert() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(TG_RELID::bigint);
    RETURN NEW;
END $$;
CREATE TRIGGER hold_artifact_insert AFTER INSERT ON trading_source_artifacts FOR EACH ROW EXECUTE FUNCTION hold_artifact_insert()`)
	if err != nil {
		t.Fatal(err)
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
	var holder int32
	if err := barrier.QueryRow(ctx, `
SELECT pg_backend_pid() FROM pg_advisory_xact_lock('trading_source_artifacts'::regclass::oid::bigint)`).Scan(&holder); err != nil {
		t.Fatal(err)
	}

	registered := make(chan error, 1)
	go func() {
		_, err := register(ctx, cmd)
		registered <- err
	}()
	artifactPID := waitForBookScopeBlocker(t, ctx, h, holder, registered)
	deleted := make(chan deletionResult, 1)
	go func() {
		receipt, err := deletion.AdmitBook(ctx, runDelete, deleteCommand(), 1, deleteRequestID)
		deleted <- deletionResult{receipt, err}
	}()
	waitForBookScopeBlocker(t, ctx, h, artifactPID, nil)
	if err := barrier.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := waitForDeletionRaceResult(t, ctx, registered); err != nil {
		t.Fatal(err)
	}
	got := waitForDeletionRaceResult(t, ctx, deleted)
	if got.err != nil || got.receipt.Affected.Artifacts != 1 {
		t.Fatalf("deletion missed the committed Artifact: %+v", got)
	}
	var captured bool
	err = h.pool.QueryRow(ctx, `
SELECT count(*)=1 FROM trading_deletion_object_tasks
WHERE request_id=$1 AND artifact_id=$2 AND object_key=$3 AND session_id=$4::text::bigint`,
		deleteRequestID, cmd.Object.ArtifactID, cmd.Object.ObjectKey, cmd.Object.SessionID).Scan(&captured)
	if err != nil || !captured {
		t.Fatalf("deletion workset missed the Object locator: %v, %v", captured, err)
	}
}

func TestArtifactRegistrationWaitsAndRejectsCommittedBookDeletion(t *testing.T) {
	h := setupBookDeletionRace(t)
	ctx, cancel := context.WithCancel(h.ctx)
	defer cancel()
	register, cmd := h.artifactRegistrar(t)
	ready := make(chan int32, 1)
	release := make(chan struct{})
	runDelete := h.bookDeleteRunner(t, func(ctx context.Context, scope *database.Scope) error {
		var pid int32
		if err := scope.Scan(ctx, h.pool, "SELECT pg_backend_pid()", nil, &pid); err != nil {
			return err
		}
		ready <- pid
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})

	deleted := make(chan deletionResult, 1)
	go func() {
		receipt, err := deletion.AdmitBook(ctx, runDelete, deleteCommand(), 1, deleteRequestID)
		deleted <- deletionResult{receipt, err}
	}()
	deletionPID := waitForDeletionRaceResult(t, ctx, ready)
	registered := make(chan error, 1)
	go func() {
		_, err := register(ctx, cmd)
		registered <- err
	}()
	waitForBookScopeBlocker(t, ctx, h, deletionPID, registered)
	close(release)

	got := waitForDeletionRaceResult(t, ctx, deleted)
	if got.err != nil || got.receipt.Affected.Artifacts != 0 {
		t.Fatalf("deletion got a provisional Artifact: %+v", got)
	}
	if err := waitForDeletionRaceResult(t, ctx, registered); !errors.Is(err, importartifact.ErrDeleted) {
		t.Fatalf("committed deletion did not block registration: %v", err)
	}

	var clean bool
	err := h.pool.QueryRow(ctx, `
SELECT NOT EXISTS(SELECT 1 FROM trading_source_artifacts)
   AND NOT EXISTS(SELECT 1 FROM trading_idempotency WHERE operation_id='uploadTradingImportArtifact')
   AND (SELECT version=0 FROM trading_import_sessions WHERE id=$1::text::bigint)`, cmd.Object.SessionID).Scan(&clean)
	if err != nil || !clean {
		t.Fatalf("blocked registration left partial state: %t, %v", clean, err)
	}
}
