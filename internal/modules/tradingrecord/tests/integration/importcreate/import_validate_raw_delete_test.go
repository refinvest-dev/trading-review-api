package importcreate_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/bookdeletion"
)

const (
	rawDeleteRequestID int64 = 9223372036854775700
	tradeArtifactID    int64 = 800
)

// Core-compatible projection of the tables the Raw-only admission reads and writes besides the Run tables that
// validateSchema already holds: V3 attempts carry compute_job_id, and the task tables mirror the deletion fixture
// without its own Run/attempt/dispatch stand-ins.
const rawDeleteOnValidateSchema = `
ALTER TABLE trading_deleted_resources ADD FOREIGN KEY (deletion_request_id) REFERENCES trading_deletion_requests(id);
CREATE UNIQUE INDEX trading_deletion_original_scope_uq ON trading_deletion_requests(owner_member_id,target_type,target_id);
ALTER TABLE trading_source_artifacts ADD COLUMN version bigint NOT NULL DEFAULT 0;
ALTER TABLE trading_normalization_attempts ADD COLUMN IF NOT EXISTS compute_job_id varchar(160);
CREATE TABLE IF NOT EXISTS trading_artifact_read_grants (
    token_hash char(64) PRIMARY KEY,
    artifact_id bigint NOT NULL REFERENCES trading_source_artifacts(id),
    logical_job_id uuid NOT NULL,
    session_id bigint NOT NULL REFERENCES trading_import_sessions(id)
);
CREATE TABLE trading_deletion_worksets (
    request_id bigint PRIMARY KEY REFERENCES trading_deletion_requests(id), captured_at timestamptz NOT NULL,
    legacy_copies_verified_at timestamptz
);
CREATE TABLE trading_deletion_session_tasks (
    request_id bigint NOT NULL REFERENCES trading_deletion_requests(id), session_id bigint NOT NULL,
    book_id bigint NOT NULL, account_id bigint NOT NULL, PRIMARY KEY (request_id,session_id)
);
CREATE TABLE trading_deletion_object_tasks (
    request_id bigint NOT NULL REFERENCES trading_deletion_requests(id), artifact_id bigint NOT NULL,
    object_key text, session_id bigint, artifact_role text, verified_at timestamptz, PRIMARY KEY (request_id,artifact_id)
);
CREATE TABLE trading_deletion_runtime_tasks (
    request_id bigint NOT NULL REFERENCES trading_deletion_requests(id), run_id uuid NOT NULL, attempt_token uuid NOT NULL,
    compute_job_id varchar(160), deletion_generation bigint NOT NULL, current_deletion_generation bigint NOT NULL,
    session_id bigint, verified_at timestamptz, PRIMARY KEY (request_id,run_id,attempt_token)
);
CREATE TABLE trading_deletion_dispatch_tasks (
    request_id bigint NOT NULL REFERENCES trading_deletion_requests(id), dispatch_id uuid NOT NULL, run_id uuid NOT NULL,
    compute_key char(64) NOT NULL, PRIMARY KEY (request_id,dispatch_id)
);
CREATE TABLE trading_deletion_copy_tasks (
    request_id bigint NOT NULL REFERENCES trading_deletion_requests(id), scope_type text NOT NULL, scope_id text NOT NULL,
    artifact_role text NOT NULL DEFAULT '', verified_at timestamptz, PRIMARY KEY (request_id,scope_type,scope_id,artifact_role)
);`

// withRawDelete adds the Raw-only deletion tables to a Validate rig so one database holds both writers.
func (r validateRig) withRawDelete(t *testing.T) artifactdelete.Execute {
	t.Helper()
	bookdeletion.InstallRequests(t, r.ctx, r.pool)
	if _, err := r.pool.Exec(r.ctx, rawDeleteOnValidateSchema); err != nil {
		t.Fatal("prepare isolated Raw-only deletion schema:", err)
	}
	for _, name := range []string{"0001_raw_upload_candidates.sql", "0008_raw_artifact_deletion_details.sql", "0009_raw_deletion_normalization_inventory.sql"} {
		raw, err := os.ReadFile("../../../../../../migrations/tradingrecord/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.pool.Exec(r.ctx, string(raw)); err != nil {
			t.Fatal("apply "+name+":", err)
		}
	}

	execute, err := recorddeletion.NewRawArtifact(r.pool, r.runner, r.lockRawMember)
	if err != nil {
		t.Fatal(err)
	}
	return execute
}

func (r validateRig) lockRawMember(ctx context.Context, scope *database.Scope, member, revision int64) error {
	var allowed bool
	var current int64
	if err := scope.Scan(ctx, r.pool, `SELECT allowed,revision FROM auth_member_access WHERE member_id=$1 FOR SHARE`,
		[]any{member}, &allowed, &current); err != nil {
		return err
	}
	if !allowed {
		return artifactdelete.ErrAuthorityDenied
	}
	if current != revision {
		return artifactdelete.ErrAuthorityUnavailable
	}

	return nil
}

func rawDeleteCommand() artifactdelete.Command {
	return artifactdelete.Command{OwnerID: owner, ArtifactID: tradeArtifactID, Key: "raw-delete"}
}

func TestRawOnlyDeleteObsoletesTheRunThatValidationAdmittedFirst(t *testing.T) {
	r := newValidateRig(t, bothArtifacts...)
	deleteRaw := r.withRawDelete(t)

	if _, err := r.validate(r.ctx, r.command("validate-1")); err != nil {
		t.Fatal(err)
	}
	if _, err := deleteRaw(r.ctx, rawDeleteCommand(), 1, rawDeleteRequestID); err != nil {
		t.Fatal("Raw-only delete after an admitted validation:", err)
	}

	var runStatus, runFailure, dispatchStatus, sessionStatus, sessionFailure, userAction, retention string
	var completed, retryable, coverageUnknown bool
	var unresolved int
	err := r.pool.QueryRow(r.ctx, `
SELECT r.status,r.last_failure_code,r.completed_at IS NOT NULL,d.status,
       s.status,s.failure_code,s.failure_retryable,s.failure_user_action,
       a.retention_status,q.legacy_coverage_unknown,cardinality(x.unresolved_run_ids)
FROM trading_import_sessions s
JOIN trading_normalization_runs r ON r.id=s.active_normalization_run_id
JOIN trading_normalization_dispatches d ON d.run_id=r.id
JOIN trading_source_artifacts a ON a.id=$2
JOIN trading_deletion_requests q ON q.id=$3
JOIN trading_raw_artifact_deletion_details x ON x.request_id=q.id
WHERE s.id=$1`, r.session, tradeArtifactID, rawDeleteRequestID).
		Scan(&runStatus, &runFailure, &completed, &dispatchStatus, &sessionStatus, &sessionFailure, &retryable, &userAction,
			&retention, &coverageUnknown, &unresolved)
	if err != nil {
		t.Fatal(err)
	}
	if runStatus != "OBSOLETE" || runFailure != "SOURCE_ARTIFACT_DELETED" || !completed || dispatchStatus != "OBSOLETE" {
		t.Fatalf("the admitted Run was not made obsolete: %s %s completed=%v dispatch=%s", runStatus, runFailure, completed, dispatchStatus)
	}
	if sessionStatus != "PROCESSING_FAILED" || sessionFailure != "SOURCE_ARTIFACT_DELETED" || retryable || userAction != "REUPLOAD_REQUIRED" {
		t.Fatalf("the Session did not fail on its deleted source: %s %s retryable=%v %s", sessionStatus, sessionFailure, retryable, userAction)
	}
	if retention != "DELETION_PENDING" || coverageUnknown || unresolved != 0 {
		t.Fatalf("the Run was classified as legacy or unresolved: %s coverageUnknown=%v unresolved=%d", retention, coverageUnknown, unresolved)
	}

	var runtime, dispatches int
	if err := r.pool.QueryRow(r.ctx, `
SELECT (SELECT count(*) FROM trading_deletion_runtime_tasks WHERE request_id=$1),
       (SELECT count(*) FROM trading_deletion_dispatch_tasks WHERE request_id=$1)`, rawDeleteRequestID).Scan(&runtime, &dispatches); err != nil {
		t.Fatal(err)
	}
	if runtime != 1 || dispatches != 1 {
		t.Fatalf("the workset did not capture the admitted Run's attempt and dispatch: runtime=%d dispatch=%d", runtime, dispatches)
	}

	// A replay of the original key still reports the Session as it is now.
	view, err := r.validate(r.ctx, r.command("validate-1"))
	if err != nil || view.Status != "PROCESSING_FAILED" {
		t.Fatalf("replay after the deletion: %+v, %v", view, err)
	}
	if got := r.count(t, "trading_normalization_runs"); got != 1 {
		t.Fatalf("replay admitted another Run (%d)", got)
	}
}

func TestValidationRefusesTheSessionWhoseRawOnlyDeleteCommittedFirst(t *testing.T) {
	r := newValidateRig(t, bothArtifacts...)
	deleteRaw := r.withRawDelete(t)

	if _, err := deleteRaw(r.ctx, rawDeleteCommand(), 1, rawDeleteRequestID); err != nil {
		t.Fatal("Raw-only delete of an unvalidated Session:", err)
	}

	_, err := r.validate(r.ctx, r.command("validate-after-delete"))
	if !errors.Is(err, importvalidate.ErrArtifactDeleted) {
		t.Fatalf("validation over a deleted source = %v, want ErrArtifactDeleted", err)
	}

	for _, table := range []string{"trading_normalization_runs", "trading_normalization_attempts", "trading_normalization_dispatches", "trading_normalization_audit"} {
		if r.count(t, table) != 0 {
			t.Fatalf("%s holds rows although validation was refused", table)
		}
	}
	var status string
	var run *string
	if err := r.pool.QueryRow(r.ctx, `SELECT status,active_normalization_run_id::text FROM trading_import_sessions WHERE id=$1`, r.session).
		Scan(&status, &run); err != nil || status != "RECEIVED" || run != nil {
		t.Fatalf("the refused validation changed the Session: %s %v %v", status, run, err)
	}
	if got := r.count(t, "trading_idempotency WHERE operation_id='validateTradingImportSession'"); got != 0 {
		t.Fatalf("the refused validation kept its key claim (%d)", got)
	}
}
