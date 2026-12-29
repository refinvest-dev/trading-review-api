package importcreate_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
)

// Disposable admission-only tables. Column names and constraints mirror Core's Flyway tables the Go side
// writes (V3 Run/attempt/dispatch/audit, V10 transition control); this is not an install migration.
const validateSchema = `
ALTER TABLE trading_import_sessions ADD COLUMN active_normalization_run_id uuid;
CREATE TABLE trading_normalization_transition (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    paused boolean NOT NULL DEFAULT false
);
INSERT INTO trading_normalization_transition(singleton) VALUES (true);
CREATE TABLE trading_normalization_runs (
    id uuid PRIMARY KEY,
    retry_of_run_id uuid REFERENCES trading_normalization_runs(id),
    import_session_id bigint NOT NULL REFERENCES trading_import_sessions(id),
    trading_book_id bigint NOT NULL REFERENCES trading_books(id),
    owner_member_id bigint NOT NULL,
    input_fingerprint char(64) NOT NULL,
    logical_key char(64) NOT NULL,
    input_json jsonb NOT NULL,
    input_identity_json jsonb NOT NULL,
    target_version_set_json jsonb NOT NULL,
    instrument_terms_json jsonb NOT NULL,
    data_policy_version varchar(100) NOT NULL,
    retry_policy_version varchar(100) NOT NULL,
    retry_policy_json jsonb NOT NULL,
    result_delivery_policy_json jsonb NOT NULL,
    deletion_generation bigint NOT NULL,
    status varchar(30) NOT NULL,
    current_attempt integer NOT NULL CHECK (current_attempt >= 1),
    attempt_token uuid NOT NULL,
    compute_job_id varchar(160),
    last_failure_code varchar(80),
    next_attempt_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL,
    started_at timestamptz,
    updated_at timestamptz NOT NULL,
    completed_at timestamptz,
    version bigint NOT NULL DEFAULT 0,
    result_schema_version varchar(100) NOT NULL,
    result_hash_specification_version varchar(100) NOT NULL
);
CREATE UNIQUE INDEX trading_normalization_active_session_uq ON trading_normalization_runs(import_session_id)
    WHERE status IN ('DISPATCH_PENDING','SUBMITTED','RUNNING','RESULT_READY','PUBLISHING','RETRY_WAIT');
CREATE TABLE trading_normalization_attempts (
    run_id uuid NOT NULL REFERENCES trading_normalization_runs(id),
    attempt_number integer NOT NULL CHECK (attempt_number >= 1),
    attempt_token uuid NOT NULL UNIQUE,
    started_at timestamptz NOT NULL,
    PRIMARY KEY (run_id, attempt_number)
);
CREATE TABLE trading_normalization_dispatches (
    id uuid PRIMARY KEY,
    run_id uuid NOT NULL REFERENCES trading_normalization_runs(id),
    compute_key char(64) NOT NULL UNIQUE,
    status varchar(30) NOT NULL,
    attempt_count integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL,
    lease_owner uuid,
    lease_expires_at timestamptz,
    last_failure_code varchar(80),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    result_schema_version varchar(100) NOT NULL,
    result_hash_specification_version varchar(100) NOT NULL,
    create_started_at timestamptz
);
CREATE TABLE trading_normalization_audit (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    run_id uuid NOT NULL REFERENCES trading_normalization_runs(id),
    event varchar(40) NOT NULL,
    safe_failure_code varchar(80),
    occurred_at timestamptz NOT NULL
);
CREATE FUNCTION lock_trading_import_validate_member(target bigint, approved bigint) RETURNS boolean
LANGUAGE SQL VOLATILE SECURITY DEFINER SET search_path=pg_catalog,pg_temp
RETURN (SELECT CASE WHEN NOT allowed THEN false WHEN revision=approved THEN true ELSE NULL END
        FROM auth_member_access WHERE member_id=target AND target>0 AND approved>0 FOR SHARE);
REVOKE ALL ON FUNCTION lock_trading_import_validate_member(bigint,bigint) FROM PUBLIC;
CREATE FUNCTION lock_trading_import_retry_member(target bigint, approved bigint) RETURNS boolean
LANGUAGE SQL VOLATILE SECURITY DEFINER SET search_path=pg_catalog,pg_temp
RETURN (SELECT CASE WHEN NOT allowed THEN false WHEN revision=approved THEN true ELSE NULL END
        FROM auth_member_access WHERE member_id=target AND target>0 AND approved>0 FOR SHARE);
REVOKE ALL ON FUNCTION lock_trading_import_retry_member(bigint,bigint) FROM PUBLIC;`

type validateRig struct {
	*harness
	validate importvalidate.Execute
	session  int64
	book     int64
}

func newValidateRig(t *testing.T, artifacts ...string) validateRig {
	t.Helper()
	return newValidateRigAdmitting(t, normalizationrun.ResultPinV1, artifacts...)
}

// newValidateRigAdmitting is the rig of a process configured to admit that result pair.
func newValidateRigAdmitting(t *testing.T, pin normalizationrun.ResultPin, artifacts ...string) validateRig {
	t.Helper()
	h := admissionSetup(t)
	if _, err := h.pool.Exec(h.ctx, validateSchema); err != nil {
		t.Fatal("prepare isolated validation schema:", err)
	}

	created, err := h.admission(t, nil)(h.ctx, request(), 1)
	if err != nil {
		t.Fatal("create import:", err)
	}
	sessionID, err := strconv.ParseInt(created.ID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	bookNumber, err := strconv.ParseInt(created.TradingBookID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}

	for index, role := range artifacts {
		dialect := "AUTO"
		if role == "TRADE_HISTORY" {
			dialect = "BINANCE_USDS_TRADE_HISTORY_V1"
		}
		if _, err := h.pool.Exec(h.ctx, `
INSERT INTO trading_source_artifacts(id,import_session_id,artifact_role,filename,content_type,byte_size,content_sha256,
 dialect_candidate,retention_status,raw_expires_at,uploaded_at,object_key,wrapped_dek,key_version)
VALUES($1,$2,$3,NULL,'text/csv',$4,$5,$6,'ACTIVE',$7,$8,$9,'\x010203','k1')`,
			int64(800+index), sessionID, role, int64(100+index), strings.Repeat(string(rune('a'+index)), 64), dialect,
			time.Now().Add(24*time.Hour), time.Now().Add(-time.Hour), "fixture-"+role); err != nil {
			t.Fatal(err)
		}
	}

	validate := h.validator(t, pin)
	return validateRig{harness: h, validate: validate, session: sessionID, book: bookNumber}
}

// validator assembles the admission a process configured with that result pair would run.
func (h *harness) validator(t *testing.T, pin normalizationrun.ResultPin) importvalidate.Execute {
	t.Helper()
	validate, err := h.newValidator(pin.SchemaVersion, pin.HashSpecificationVersion)
	if err != nil {
		t.Fatal(err)
	}
	return validate
}

func (h *harness) newValidator(schema, hashSpecification string) (importvalidate.Execute, error) {
	return importing.NewValidator(h.pool, h.runner, importing.ValidateOptions{
		Run: runOptions(), ResultSchemaVersion: schema, ResultHashSpecification: hashSpecification,
	})
}

// runOptions support the pin of the fixture Session and hold the policies of a default deployment.
func runOptions() importing.RunOptions {
	stored := profile("TRADING_DATA_POLICY_V1")
	return importing.RunOptions{
		Supports: func(p command.PinProfile) bool {
			return p.DataPolicyVersion == stored.DataPolicyVersion && p.RetentionPolicy == stored.RetentionPolicy &&
				p.MaskingPolicyVersion == stored.MaskingPolicyVersion && p.EvidenceRetention == stored.EvidenceRetention &&
				p.DeletionPolicyVersion == stored.DeletionPolicyVersion && p.VersionSetJSON == stored.VersionSetJSON &&
				p.Origin == stored.Origin
		},
		RetryPolicyVersion: "TRADING_NORMALIZATION_RETRY_V1", MaxAttempts: 5, MaxElapsed: 30 * time.Minute,
		InitialDelay: 2 * time.Second, MaxDelay: time.Minute, Jitter: "FULL_JITTER", MaxAcceptedPayloadBytes: 52428800,
	}
}

func (r validateRig) command(key string) importvalidate.Command {
	return importvalidate.Command{OwnerID: owner, MemberRevision: 1, SessionID: r.session, Key: key}
}

func (r validateRig) count(t *testing.T, table string) int {
	t.Helper()
	var n int
	if err := r.pool.QueryRow(r.ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (r validateRig) assertNothingAdmitted(t *testing.T) {
	t.Helper()
	for _, table := range []string{"trading_normalization_runs", "trading_normalization_attempts", "trading_normalization_dispatches", "trading_normalization_audit"} {
		if r.count(t, table) != 0 {
			t.Fatalf("%s holds rows after a refused admission", table)
		}
	}
	var status string
	var version int64
	var run *string
	if err := r.pool.QueryRow(r.ctx, `SELECT status,version,active_normalization_run_id::text FROM trading_import_sessions WHERE id=$1`, r.session).
		Scan(&status, &version, &run); err != nil {
		t.Fatal(err)
	}
	if status != "RECEIVED" || version != 0 || run != nil {
		t.Fatalf("session changed by a refused admission: %s %d %v", status, version, run)
	}
	if got := r.count(t, "trading_idempotency WHERE operation_id='validateTradingImportSession'"); got != 0 {
		t.Fatalf("a refused admission kept its key claim (%d)", got)
	}
}

var bothArtifacts = []string{"TRADE_HISTORY", "POSITION_HISTORY"}

func TestImportValidateAdmitsRunDispatchAndSessionInOneTransaction(t *testing.T) {
	r := newValidateRig(t, bothArtifacts...)

	view, err := r.validate(r.ctx, r.command("validate-1"))
	if err != nil {
		t.Fatal(err)
	}
	if view.Status != "VALIDATING" || view.ID != strconv.FormatInt(r.session, 10) {
		t.Fatalf("view %+v", view)
	}

	for table, want := range map[string]int{
		"trading_normalization_runs": 1, "trading_normalization_attempts": 1,
		"trading_normalization_dispatches": 1, "trading_normalization_audit": 1,
	} {
		if got := r.count(t, table); got != want {
			t.Fatalf("%s holds %d rows, want %d", table, got, want)
		}
	}

	var status, runID, runStatus, dispatchStatus, event string
	var version, attempt int64
	var mapped *int64
	err = r.pool.QueryRow(r.ctx, `
SELECT s.status,s.version,s.active_normalization_run_id::text,r.status,r.current_attempt,d.status,a.event,
       (SELECT resource_id FROM trading_idempotency WHERE operation_id='validateTradingImportSession' AND request_key='validate-1')
FROM trading_import_sessions s
JOIN trading_normalization_runs r ON r.id=s.active_normalization_run_id
JOIN trading_normalization_dispatches d ON d.run_id=r.id
JOIN trading_normalization_audit a ON a.run_id=r.id
WHERE s.id=$1`, r.session).Scan(&status, &version, &runID, &runStatus, &attempt, &dispatchStatus, &event, &mapped)
	if err != nil {
		t.Fatal(err)
	}
	if status != "VALIDATING" || version != 1 || runStatus != "DISPATCH_PENDING" || attempt != 1 ||
		dispatchStatus != "PENDING" || event != "VALIDATION_ADMITTED" || mapped == nil || *mapped != r.session {
		t.Fatalf("stored admission: %s %d %s %d %s %s %v", status, version, runStatus, attempt, dispatchStatus, event, mapped)
	}

	var bookInRun, owner64 int64
	var trade bool
	if err := r.pool.QueryRow(r.ctx, `
SELECT trading_book_id, owner_member_id, input_json::text LIKE '%TRADE_HISTORY%' FROM trading_normalization_runs WHERE id=$1::uuid`,
		runID).Scan(&bookInRun, &owner64, &trade); err != nil || bookInRun != r.book || owner64 != owner || !trade {
		t.Fatalf("the Run is not bound to the Session's Book and owner: %v", err)
	}
}

func TestImportValidateReplayReturnsCurrentSessionWithoutAnotherRun(t *testing.T) {
	r := newValidateRig(t, bothArtifacts...)
	first, err := r.validate(r.ctx, r.command("validate-1"))
	if err != nil {
		t.Fatal(err)
	}

	// A later withdrawal of the raw bytes must not block recovering the committed admission.
	if _, err := r.pool.Exec(r.ctx, `UPDATE trading_source_artifacts SET raw_expires_at=$1`, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	again, err := r.validate(r.ctx, r.command("validate-1"))
	if err != nil || again.ID != first.ID || again.Status != "VALIDATING" {
		t.Fatalf("replay: %+v %v", again, err)
	}
	if r.count(t, "trading_normalization_runs") != 1 || r.count(t, "trading_normalization_audit") != 1 {
		t.Fatal("replay created a second Run")
	}

	other := r.command("validate-1")
	other.Target = `{"other":"target"}`
	if _, err := r.validate(r.ctx, other); !errors.Is(err, importvalidate.ErrPayloadConflict) {
		t.Fatalf("same key, different target: %v", err)
	}

	// A new key against the same running validation joins it without a second Run.
	joined, err := r.validate(r.ctx, r.command("validate-2"))
	if err != nil || joined.Status != "VALIDATING" || r.count(t, "trading_normalization_runs") != 1 {
		t.Fatalf("join: %+v %v", joined, err)
	}
}

func TestImportValidateRefusalRollsBackTheKeyClaim(t *testing.T) {
	for name, tc := range map[string]struct {
		artifacts []string
		change    string
		want      error
	}{
		"missing artifact": {artifacts: []string{"TRADE_HISTORY"}, want: importvalidate.ErrMissingArtifact},
		"deleted raw":      {artifacts: bothArtifacts, change: `UPDATE trading_source_artifacts SET retention_status='DELETED',object_key=NULL,wrapped_dek=NULL WHERE artifact_role='TRADE_HISTORY'`, want: importvalidate.ErrArtifactDeleted},
		"expired raw":      {artifacts: bothArtifacts, change: `UPDATE trading_source_artifacts SET raw_expires_at=now()-interval '1 second'`, want: importvalidate.ErrArtifactExpired},
		"wrong dialect":    {artifacts: bothArtifacts, change: `UPDATE trading_source_artifacts SET dialect_candidate='BINANCE_USDS_POSITION_HISTORY_V1' WHERE artifact_role='TRADE_HISTORY'`, want: importvalidate.ErrRequestInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			r := newValidateRig(t, tc.artifacts...)
			if tc.change != "" {
				if _, err := r.pool.Exec(r.ctx, tc.change); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := r.validate(r.ctx, r.command("validate-1")); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			r.assertNothingAdmitted(t)
		})
	}
}

func TestImportValidateRejectsTargetStateAndScopeProblems(t *testing.T) {
	r := newValidateRig(t, bothArtifacts...)

	target := r.command("validate-target")
	target.Target = `{"other":"target"}`
	if _, err := r.validate(r.ctx, target); !errors.Is(err, importvalidate.ErrVersionUnavailable) {
		t.Fatalf("a target that is not the stored pin: %v", err)
	}
	r.assertNothingAdmitted(t)

	wrongOwner := r.command("validate-owner")
	wrongOwner.OwnerID = owner + 1
	if _, err := r.validate(r.ctx, wrongOwner); err == nil || errors.Is(err, importvalidate.ErrOutcomeUnknown) {
		t.Fatalf("a foreign owner reached the Session: %v", err)
	}
	missing := r.command("validate-missing")
	missing.SessionID = r.session + 12345
	if _, err := r.validate(r.ctx, missing); !errors.Is(err, importvalidate.ErrNotFound) {
		t.Fatalf("an absent Session: %v", err)
	}

	if _, err := r.pool.Exec(r.ctx, `UPDATE trading_import_sessions SET status='ACCEPTED' WHERE id=$1`, r.session); err != nil {
		t.Fatal(err)
	}
	if _, err := r.validate(r.ctx, r.command("validate-state")); !errors.Is(err, importvalidate.ErrStateConflict) {
		t.Fatalf("an accepted Session: %v", err)
	}
	if r.count(t, "trading_normalization_runs") != 0 || r.count(t, "trading_idempotency WHERE operation_id='validateTradingImportSession'") != 0 {
		t.Fatal("a state conflict left a Run or a key claim")
	}

	if _, err := r.pool.Exec(r.ctx, `UPDATE trading_import_sessions SET status='RECEIVED',deletion_pending=true WHERE id=$1`, r.session); err != nil {
		t.Fatal(err)
	}
	if _, err := r.validate(r.ctx, r.command("validate-pending")); !errors.Is(err, importvalidate.ErrDeleted) {
		t.Fatalf("a Session with a pending deletion: %v", err)
	}
}

func TestImportValidateTransitionPauseRefusesEverythingIncludingReplay(t *testing.T) {
	r := newValidateRig(t, bothArtifacts...)
	if _, err := r.validate(r.ctx, r.command("validate-1")); err != nil {
		t.Fatal(err)
	}

	if _, err := r.pool.Exec(r.ctx, `UPDATE trading_normalization_transition SET paused=true`); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"validate-1", "validate-new"} {
		if _, err := r.validate(r.ctx, r.command(key)); !errors.Is(err, importvalidate.ErrUnavailable) {
			t.Fatalf("paused control accepted %s: %v", key, err)
		}
	}
	if r.count(t, "trading_idempotency WHERE operation_id='validateTradingImportSession'") != 1 {
		t.Fatal("a paused admission left a key claim")
	}

	if _, err := r.pool.Exec(r.ctx, `UPDATE trading_normalization_transition SET paused=false`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.validate(r.ctx, r.command("validate-1")); err != nil {
		t.Fatalf("replay after resume: %v", err)
	}
}

func TestImportValidateChecksTheMemberBeforeTouchingTheSession(t *testing.T) {
	r := newValidateRig(t, bothArtifacts...)

	stale := r.command("validate-stale")
	stale.MemberRevision = 2
	if _, err := r.validate(r.ctx, stale); !errors.Is(err, importvalidate.ErrAuthorityUnavailable) {
		t.Fatalf("a stale revision: %v", err)
	}

	if _, err := r.other.Exec(r.ctx, `UPDATE auth_member_access SET allowed=false,revision=2 WHERE member_id=$1`, owner); err != nil {
		t.Fatal(err)
	}
	denied := r.command("validate-denied")
	denied.MemberRevision = 2
	if _, err := r.validate(r.ctx, denied); !errors.Is(err, importvalidate.ErrAuthorityDenied) {
		t.Fatalf("a revoked Member: %v", err)
	}
	r.assertNothingAdmitted(t)

	if _, err := r.pool.Exec(r.ctx, `DROP FUNCTION lock_trading_import_validate_member(bigint,bigint)`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.validate(r.ctx, r.command("validate-nofn")); !errors.Is(err, importvalidate.ErrAuthorityUnavailable) {
		t.Fatalf("a missing Auth function: %v", err)
	}
}

func TestImportValidateMemberLockWaitsForRevocation(t *testing.T) {
	r := newValidateRig(t, bothArtifacts...)
	tx, err := r.other.Begin(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(r.ctx, `UPDATE auth_member_access SET allowed=false,revision=2 WHERE member_id=$1`, owner); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := r.validate(r.ctx, r.command("validate-race"))
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("admission did not wait for the Member row: %v", err)
	case <-time.After(300 * time.Millisecond):
	}

	if err := tx.Commit(r.ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, importvalidate.ErrAuthorityDenied) {
		t.Fatalf("a Member revoked while waiting: %v", err)
	}
	r.assertNothingAdmitted(t)
}

// admittedPairs is the result pair of every stored Run and dispatch.
func (r validateRig) admittedPairs(t *testing.T) []string {
	t.Helper()
	var pairs []string
	if err := r.pool.QueryRow(r.ctx, `
SELECT array_agg(result_schema_version||'/'||result_hash_specification_version) FROM (
  SELECT result_schema_version,result_hash_specification_version FROM trading_normalization_runs
  UNION ALL SELECT result_schema_version,result_hash_specification_version FROM trading_normalization_dispatches) pairs`).
		Scan(&pairs); err != nil {
		t.Fatal(err)
	}
	return pairs
}

func TestImportValidateAdmitsTheConfiguredPairAndKeepsItOnReplay(t *testing.T) {
	for name, tc := range map[string]struct{ first, later normalizationrun.ResultPin }{
		"V2 then a rollback to V1": {normalizationrun.ResultPinV2, normalizationrun.ResultPinV1},
		"V1 then a switch to V2":   {normalizationrun.ResultPinV1, normalizationrun.ResultPinV2},
	} {
		t.Run(name, func(t *testing.T) {
			r := newValidateRig(t, bothArtifacts...)
			if _, err := r.validator(t, tc.first)(r.ctx, r.command("validate-1")); err != nil {
				t.Fatal(err)
			}
			stored := tc.first.SchemaVersion + "/" + tc.first.HashSpecificationVersion
			var logical, inputSet string
			if err := r.pool.QueryRow(r.ctx, `SELECT logical_key,input_fingerprint FROM trading_normalization_runs`).
				Scan(&logical, &inputSet); err != nil {
				t.Fatal(err)
			}
			want, err := normalizationrun.LogicalKey(owner, inputSet, 0, tc.first)
			if err != nil || want != logical {
				t.Fatal("logical key of another pair", logical, want, err)
			}

			changed := r.validator(t, tc.later)
			for _, key := range []string{"validate-1", "validate-2"} {
				if _, err := changed(r.ctx, r.command(key)); err != nil {
					t.Fatal(key, err)
				}
			}
			if got := r.admittedPairs(t); len(got) != 2 || got[0] != stored || got[1] != stored {
				t.Fatal("the pair followed the configuration", got)
			}
		})
	}
}

func TestImportValidatorRefusesAnUnsupportedResultPair(t *testing.T) {
	h := admissionSetup(t)
	v1, v2 := normalizationrun.ResultPinV1, normalizationrun.ResultPinV2
	for name, pin := range map[string][2]string{
		"missing":   {"", ""},
		"half":      {v1.SchemaVersion, ""},
		"crossed":   {v2.SchemaVersion, v1.HashSpecificationVersion},
		"unknown":   {"TRADING_NORMALIZATION_RESULT_V3", "TRADING_NORMALIZATION_RESULT_HASH_V3"},
		"lowercase": {"trading_normalization_result_v1", v1.HashSpecificationVersion},
	} {
		if validate, err := h.newValidator(pin[0], pin[1]); err == nil || validate != nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
