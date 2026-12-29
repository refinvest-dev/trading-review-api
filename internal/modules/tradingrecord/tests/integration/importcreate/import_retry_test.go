package importcreate_test

import (
	"context"
	"errors"
	stdmaps "maps"
	"strconv"
	"sync"
	"testing"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importretry"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
)

// retryRig is a Session whose first Run failed and may be retried.
type retryRig struct {
	validateRig
	retry importretry.Execute
	first string
}

func (r validateRig) retrier(t *testing.T) importretry.Execute {
	t.Helper()
	options := runOptions()
	options.RetryPolicyVersion, options.MaxAttempts = "TRADING_NORMALIZATION_RETRY_V2", 3
	retry, err := importing.NewRetrier(r.pool, r.runner, options)
	if err != nil {
		t.Fatal(err)
	}
	return retry
}

func newRetryRig(t *testing.T) retryRig {
	t.Helper()
	return newRetryRigAdmitting(t, normalizationrun.ResultPinV1)
}

func newRetryRigAdmitting(t *testing.T, pin normalizationrun.ResultPin) retryRig {
	t.Helper()
	r := retryRig{validateRig: newValidateRigAdmitting(t, pin, bothArtifacts...)}
	r.retry = r.retrier(t)
	if _, err := r.validate(r.ctx, r.command("validate-1")); err != nil {
		t.Fatal(err)
	}
	r.first = r.failActiveRun(t)
	return r
}

// failActiveRun writes what a Worker writes when an attempt ends in a failure the owner may retry.
func (r validateRig) failActiveRun(t *testing.T) string {
	t.Helper()
	var run string
	if err := r.pool.QueryRow(r.ctx, `
WITH run AS (
  UPDATE trading_normalization_runs SET status='TERMINAL_FAILURE',last_failure_code='TEMPORARY_DEPENDENCY_FAILURE',
    completed_at=clock_timestamp(),updated_at=clock_timestamp(),version=version+1
  WHERE id=(SELECT active_normalization_run_id FROM trading_import_sessions WHERE id=$1) RETURNING id
), dispatch AS (
  UPDATE trading_normalization_dispatches SET status='TERMINAL_FAILURE',lease_owner=NULL,lease_expires_at=NULL,
    updated_at=clock_timestamp() WHERE run_id=(SELECT id FROM run) AND status<>'OBSOLETE' RETURNING id
), session AS (
  UPDATE trading_import_sessions SET status='PROCESSING_FAILED',failure_code='TEMPORARY_DEPENDENCY_FAILURE',
    failure_retryable=true,failure_user_action='RETRY',failure_occurred_at=clock_timestamp(),
    updated_at=clock_timestamp(),version=version+1 WHERE id=$1 RETURNING id
)
SELECT run.id::text FROM run,dispatch,session`, r.session).Scan(&run); err != nil {
		t.Fatal(err)
	}
	return run
}

func (r validateRig) retryCommand(key string) importretry.Command {
	return importretry.Command{OwnerID: owner, MemberRevision: 1, SessionID: r.session, Key: key}
}

// rows is the whole content of the tables that an admission writes, so that nothing it changes goes unseen.
func (r validateRig) rows(t *testing.T) map[string]string {
	t.Helper()
	content := map[string]string{}
	for _, table := range []string{"trading_import_sessions", "trading_source_artifacts", "trading_normalization_runs",
		"trading_normalization_attempts", "trading_normalization_dispatches", "trading_normalization_audit", "trading_idempotency"} {
		var text string
		if err := r.pool.QueryRow(r.ctx, `SELECT COALESCE(string_agg(to_jsonb(x)::text,E'\n' ORDER BY to_jsonb(x)::text),'') FROM `+table+` x`).
			Scan(&text); err != nil {
			t.Fatal(table, err)
		}
		content[table] = text
	}
	return content
}

func (r validateRig) activeRun(t *testing.T) (run, status string) {
	t.Helper()
	if err := r.pool.QueryRow(r.ctx, `SELECT active_normalization_run_id::text,status FROM trading_import_sessions WHERE id=$1`,
		r.session).Scan(&run, &status); err != nil {
		t.Fatal(err)
	}
	return run, status
}

func (r validateRig) execute(t *testing.T, query string, args ...any) {
	t.Helper()
	if tag, err := r.pool.Exec(r.ctx, query, args...); err != nil || tag.RowsAffected() == 0 {
		t.Fatal(tag, err)
	}
}

func TestImportRetryAdmitsOneRunThatFollowsTheFailedOne(t *testing.T) {
	for _, pin := range []normalizationrun.ResultPin{normalizationrun.ResultPinV1, normalizationrun.ResultPinV2} {
		t.Run(pin.SchemaVersion, func(t *testing.T) {
			r := newRetryRigAdmitting(t, pin)
			previous := func() string {
				var text string
				if err := r.pool.QueryRow(r.ctx, `
SELECT to_jsonb(r)::text||(SELECT to_jsonb(a)::text FROM trading_normalization_attempts a WHERE a.run_id=r.id)
  ||(SELECT to_jsonb(d)::text FROM trading_normalization_dispatches d WHERE d.run_id=r.id)
  ||(SELECT string_agg(to_jsonb(e)::text,'' ORDER BY e.id) FROM trading_normalization_audit e WHERE e.run_id=r.id)
FROM trading_normalization_runs r WHERE r.id=$1::uuid`, r.first).Scan(&text); err != nil {
					t.Fatal(err)
				}
				return text
			}
			before := previous()

			view, err := r.retry(r.ctx, r.retryCommand("retry-1"))
			if err != nil || view.Status != "VALIDATING" || view.ID != strconv.FormatInt(r.session, 10) || view.Failure != nil {
				t.Fatalf("%+v %v", view, err)
			}
			if previous() != before {
				t.Fatal("the failed Run, its attempt, dispatch or audit changed")
			}

			var ok bool
			if err := r.pool.QueryRow(r.ctx, `
SELECT n.id=s.active_normalization_run_id AND n.retry_of_run_id=o.id AND n.id<>o.id
  AND n.status='DISPATCH_PENDING' AND n.current_attempt=1 AND n.attempt_token<>o.attempt_token
  AND (n.input_fingerprint,n.logical_key,n.input_json,n.input_identity_json,n.target_version_set_json,n.instrument_terms_json,
       n.data_policy_version,n.deletion_generation,n.result_schema_version,n.result_hash_specification_version,
       n.owner_member_id,n.trading_book_id)
    = (o.input_fingerprint,o.logical_key,o.input_json,o.input_identity_json,o.target_version_set_json,o.instrument_terms_json,
       o.data_policy_version,o.deletion_generation,o.result_schema_version,o.result_hash_specification_version,
       o.owner_member_id,o.trading_book_id)
  AND n.retry_policy_version='TRADING_NORMALIZATION_RETRY_V2' AND n.retry_policy_json->>'maxAttempts'='3'
  AND o.retry_policy_version='TRADING_NORMALIZATION_RETRY_V1'
  AND a.attempt_token=n.attempt_token AND a.attempt_number=1
  AND d.status='PENDING' AND d.compute_key<>od.compute_key AND d.lease_owner IS NULL
  AND (d.result_schema_version,d.result_hash_specification_version)=(n.result_schema_version,n.result_hash_specification_version)
  AND e.event='EXPLICIT_RETRY'
  AND s.status='VALIDATING' AND s.validation_started_at=n.created_at AND s.updated_at=n.created_at
  AND num_nonnulls(s.failure_code,s.failure_retryable,s.failure_user_action,s.failure_occurred_at)=0
FROM trading_import_sessions s
JOIN trading_normalization_runs o ON o.id=$2::uuid JOIN trading_normalization_dispatches od ON od.run_id=o.id
JOIN trading_normalization_runs n ON n.import_session_id=s.id AND n.id<>o.id
JOIN trading_normalization_attempts a ON a.run_id=n.id JOIN trading_normalization_dispatches d ON d.run_id=n.id
JOIN trading_normalization_audit e ON e.run_id=n.id WHERE s.id=$1`, r.session, r.first).Scan(&ok); err != nil || !ok {
				t.Fatal("the retried Run does not follow the failed one:", ok, err)
			}
			if r.count(t, "trading_normalization_runs") != 2 ||
				r.count(t, "trading_idempotency WHERE operation_id='retryTradingImportSession' AND resource_id="+strconv.FormatInt(r.session, 10)) != 1 {
				t.Fatal("one Run and one key mapping are expected")
			}
		})
	}
}

func TestImportRetryKeysConvergeOnTheRunningRunAndFollowANewFailure(t *testing.T) {
	r := newRetryRig(t)
	must := func(key, status string, runs int) {
		t.Helper()
		view, err := r.retry(r.ctx, r.retryCommand(key))
		if err != nil || view.Status != status || r.count(t, "trading_normalization_runs") != runs {
			t.Fatalf("%s: %s %v, %d Runs", key, view.Status, err, r.count(t, "trading_normalization_runs"))
		}
	}

	must("retry-1", "VALIDATING", 2)
	must("retry-1", "VALIDATING", 2)
	must("retry-2", "VALIDATING", 2)
	if r.count(t, "trading_idempotency WHERE operation_id='retryTradingImportSession'") != 2 {
		t.Fatal("the second key was not recorded")
	}

	// A committed key never starts another Run, not even after the raw files are gone.
	second := r.failActiveRun(t)
	r.execute(t, `UPDATE trading_source_artifacts SET raw_expires_at=now()-interval '1 second'`)
	must("retry-1", "PROCESSING_FAILED", 2)
	must("retry-2", "PROCESSING_FAILED", 2)
	r.execute(t, `UPDATE trading_source_artifacts SET raw_expires_at=now()+interval '1 day'`)

	must("retry-3", "VALIDATING", 3)
	third, _ := r.activeRun(t)
	if r.count(t, "trading_normalization_runs WHERE id='"+third+"' AND retry_of_run_id='"+second+"'") != 1 {
		t.Fatal("the third Run does not follow the second")
	}
}

func TestImportRetryKeyBelongsToOneSession(t *testing.T) {
	r := newRetryRig(t)
	other := request()
	other.Key = "request-2"
	created, err := r.admission(t, nil)(r.ctx, other, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.retry(r.ctx, r.retryCommand("retry-1")); err != nil {
		t.Fatal(err)
	}

	cmd := r.retryCommand("retry-1")
	cmd.SessionID, _ = strconv.ParseInt(created.ID, 10, 64)
	if _, err := r.retry(r.ctx, cmd); !errors.Is(err, importretry.ErrPayloadConflict) {
		t.Fatal(err)
	}
	cmd.Key = "retry-other"
	if _, err := r.retry(r.ctx, cmd); !errors.Is(err, importretry.ErrStateConflict) {
		t.Fatal("a Session that was never validated:", err)
	}
	// The validation of the same Session holds another namespace, so its key can be used here.
	if _, err := r.retry(r.ctx, r.retryCommand("validate-1")); err != nil {
		t.Fatal(err)
	}
}

func TestImportRetryRefusalChangesNothing(t *testing.T) {
	const (
		trade  = `UPDATE trading_source_artifacts SET `
		run    = `UPDATE trading_normalization_runs SET `
		parent = `UPDATE trading_import_sessions SET `
	)
	for name, tc := range map[string]struct {
		change string
		want   error
	}{
		"trade expired":            {trade + `raw_expires_at=now() WHERE id=800`, importretry.ErrArtifactExpired},
		"position expired":         {trade + `raw_expires_at=now() WHERE id=801`, importretry.ErrArtifactExpired},
		"trade deletion pending":   {trade + `retention_status='DELETION_PENDING' WHERE id=800`, importretry.ErrArtifactDeleted},
		"position deleted":         {trade + `retention_status='DELETED' WHERE id=801`, importretry.ErrArtifactDeleted},
		"expired and cleaned":      {trade + `retention_status='DELETED',raw_expires_at=now()-interval '1 day' WHERE id=800`, importretry.ErrArtifactExpired},
		"other content":            {trade + `content_sha256=repeat('d',64) WHERE id=800`, importretry.ErrIdentityConflict},
		"one role only":            {`DELETE FROM trading_source_artifacts WHERE id=801`, importretry.ErrIntegrity},
		"not retryable":            {parent + `failure_retryable=false`, importretry.ErrStateConflict},
		"failure without decision": {parent + `failure_retryable=NULL`, importretry.ErrIntegrity},
		"received":                 {parent + `status='RECEIVED'`, importretry.ErrStateConflict},
		"rejected":                 {parent + `status='REJECTED'`, importretry.ErrStateConflict},
		"validating, Run failed":   {parent + `status='VALIDATING'`, importretry.ErrStateConflict},
		"deletion pending":         {parent + `deletion_pending=true`, importretry.ErrDeleted},
		"no active Run":            {parent + `active_normalization_run_id=NULL`, importretry.ErrIntegrity},
		"Run not terminal":         {run + `status='OBSOLETE'`, importretry.ErrIntegrity},
		"Run of another pair":      {run + `result_schema_version='TRADING_NORMALIZATION_RESULT_V9'`, importretry.ErrIntegrity},
		"Run fingerprint":          {run + `input_fingerprint=repeat('d',64)`, importretry.ErrIntegrity},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRetryRig(t)
			r.execute(t, tc.change)
			before := r.rows(t)
			if _, err := r.retry(r.ctx, r.retryCommand("retry-1")); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if !stdmaps.Equal(before, r.rows(t)) {
				t.Fatal("a refused retry changed a row or kept its key")
			}
		})
	}
}

func TestImportRetryRefusesAWithdrawnPinAndAForeignScope(t *testing.T) {
	r := newRetryRig(t)
	before := r.rows(t)

	withdrawn := runOptions()
	supports := withdrawn.Supports
	withdrawn.Supports = func(command.PinProfile) bool { return false }
	retry, err := importing.NewRetrier(r.pool, r.runner, withdrawn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := retry(r.ctx, r.retryCommand("retry-1")); !errors.Is(err, importretry.ErrVersionUnavailable) {
		t.Fatal(err)
	}

	foreign := r.retryCommand("retry-1")
	foreign.OwnerID++
	if _, err := r.retry(r.ctx, foreign); err == nil {
		t.Fatal("a foreign owner retried the Session")
	}
	absent := r.retryCommand("retry-1")
	absent.SessionID += 12345
	if _, err := r.retry(r.ctx, absent); !errors.Is(err, importretry.ErrNotFound) {
		t.Fatal(err)
	}
	if !stdmaps.Equal(before, r.rows(t)) {
		t.Fatal("a refused retry changed a row or kept its key")
	}

	// The key was not consumed, and support that comes back opens the same retry.
	withdrawn.Supports = supports
	if retry, err = importing.NewRetrier(r.pool, r.runner, withdrawn); err != nil {
		t.Fatal(err)
	}
	if _, err := retry(r.ctx, r.retryCommand("retry-1")); err != nil {
		t.Fatal(err)
	}
}

func TestImportRetryObeysThePauseAndItsOwnMemberFunction(t *testing.T) {
	r := newRetryRig(t)
	if _, err := r.retry(r.ctx, r.retryCommand("retry-1")); err != nil {
		t.Fatal(err)
	}
	before := r.rows(t)

	r.execute(t, `UPDATE trading_normalization_transition SET paused=true`)
	for _, key := range []string{"retry-1", "retry-2"} {
		if _, err := r.retry(r.ctx, r.retryCommand(key)); !errors.Is(err, importretry.ErrUnavailable) {
			t.Fatalf("%s while paused: %v", key, err)
		}
	}
	r.execute(t, `UPDATE trading_normalization_transition SET paused=false`)

	stale := r.retryCommand("retry-2")
	stale.MemberRevision = 2
	if _, err := r.retry(r.ctx, stale); !errors.Is(err, importretry.ErrAuthorityUnavailable) {
		t.Fatal("a stale revision:", err)
	}
	if _, err := r.pool.Exec(r.ctx, `DROP FUNCTION lock_trading_import_validate_member(bigint,bigint)`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.retry(r.ctx, r.retryCommand("retry-1")); err != nil {
		t.Fatal("a retry used the validation function:", err)
	}
	r.execute(t, `UPDATE auth_member_access SET allowed=false,revision=2 WHERE member_id=$1`, owner)
	if _, err := r.retry(r.ctx, stale); !errors.Is(err, importretry.ErrAuthorityDenied) {
		t.Fatal("a revoked Member:", err)
	}
	if _, err := r.pool.Exec(r.ctx, `DROP FUNCTION lock_trading_import_retry_member(bigint,bigint)`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.retry(r.ctx, r.retryCommand("retry-1")); !errors.Is(err, importretry.ErrAuthorityUnavailable) {
		t.Fatal("a missing Auth function:", err)
	}
	if !stdmaps.Equal(before, r.rows(t)) {
		t.Fatal("a refused retry changed a row or kept its key")
	}
}

func TestConcurrentImportRetriesAdmitOneRun(t *testing.T) {
	for name, key := range map[string]func(int) string{
		"one key":        func(int) string { return "retry-1" },
		"different keys": func(i int) string { return "retry-" + strconv.Itoa(i) },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRetryRig(t)
			const callers = 8
			views, errs := make([]importsession.SessionView, callers), make([]error, callers)
			var started, done sync.WaitGroup
			started.Add(1)
			for i := range callers {
				done.Go(func() {
					started.Wait()
					views[i], errs[i] = r.retry(r.ctx, r.retryCommand(key(i)))
				})
			}
			started.Done()
			done.Wait()

			accepted := 0
			for i, err := range errs {
				if err == nil && views[i].Status == "VALIDATING" {
					accepted++
				} else if !errors.Is(err, importretry.ErrConcurrent) {
					t.Fatalf("caller %d: %+v %v", i, views[i], err)
				}
			}
			if accepted == 0 || r.count(t, "trading_normalization_runs") != 2 || r.count(t, "trading_normalization_dispatches") != 2 {
				t.Fatalf("%d accepted, %d Runs", accepted, r.count(t, "trading_normalization_runs"))
			}
		})
	}
}

// The server ends the connection while it commits, so the client cannot know the outcome. The same key settles it.
func TestImportRetryWithALostCommitAnswer(t *testing.T) {
	r := newRetryRig(t)
	if _, err := r.pool.Exec(r.ctx, `
CREATE FUNCTION break_commit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN PERFORM pg_terminate_backend(pg_backend_pid()); RETURN NULL; END; $$;
CREATE CONSTRAINT TRIGGER break_commit AFTER INSERT ON trading_normalization_runs
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION break_commit()`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.retry(r.ctx, r.retryCommand("retry-1")); !errors.Is(err, importretry.ErrOutcomeUnknown) {
		t.Fatalf("got %v, want ErrOutcomeUnknown", err)
	}

	if _, err := r.pool.Exec(r.ctx, `DROP TRIGGER break_commit ON trading_normalization_runs`); err != nil {
		t.Fatal(err)
	}
	view, err := r.retry(r.ctx, r.retryCommand("retry-1"))
	if err != nil || view.Status != "VALIDATING" || r.count(t, "trading_normalization_runs") != 2 {
		t.Fatalf("%+v %v, %d Runs", view, err, r.count(t, "trading_normalization_runs"))
	}
}

func TestImportRetryAndRawOnlyDeletionInBothOrders(t *testing.T) {
	t.Run("retry first", func(t *testing.T) {
		r := newRetryRig(t)
		deleteRaw := r.withRawDelete(t)
		if _, err := r.retry(r.ctx, r.retryCommand("retry-1")); err != nil {
			t.Fatal(err)
		}
		second, _ := r.activeRun(t)
		if _, err := deleteRaw(r.ctx, rawDeleteCommand(), 1, rawDeleteRequestID); err != nil {
			t.Fatal(err)
		}

		if r.count(t, "trading_normalization_runs WHERE id='"+second+"' AND status='OBSOLETE'") != 1 ||
			r.count(t, "trading_normalization_runs WHERE id='"+r.first+"' AND status='TERMINAL_FAILURE'") != 1 {
			t.Fatal("the deletion must end the retried Run and leave the failed one")
		}
		if view, err := r.retry(r.ctx, r.retryCommand("retry-1")); err != nil || view.Status != "PROCESSING_FAILED" {
			t.Fatalf("%+v %v", view, err)
		}
		if _, err := r.retry(r.ctx, r.retryCommand("retry-2")); !errors.Is(err, importretry.ErrArtifactDeleted) {
			t.Fatal(err)
		}
	})

	t.Run("deletion first", func(t *testing.T) {
		r := newRetryRig(t)
		deleteRaw := r.withRawDelete(t)
		if _, err := deleteRaw(r.ctx, rawDeleteCommand(), 1, rawDeleteRequestID); err != nil {
			t.Fatal(err)
		}
		before := r.rows(t)
		if _, err := r.retry(r.ctx, r.retryCommand("retry-1")); !errors.Is(err, importretry.ErrArtifactDeleted) {
			t.Fatal(err)
		}
		if !stdmaps.Equal(before, r.rows(t)) {
			t.Fatal("a refused retry changed a row or kept its key")
		}
	})

	t.Run("together", func(t *testing.T) {
		r := newRetryRig(t)
		deleteRaw := r.withRawDelete(t)
		var retryErr, deleteErr error
		var both sync.WaitGroup
		both.Go(func() { _, retryErr = r.retry(r.ctx, r.retryCommand("retry-1")) })
		both.Go(func() { _, deleteErr = deleteRaw(r.ctx, rawDeleteCommand(), 1, rawDeleteRequestID) })
		both.Wait()

		if deleteErr != nil || retryErr != nil && !errors.Is(retryErr, importretry.ErrArtifactDeleted) && !errors.Is(retryErr, importretry.ErrConcurrent) {
			t.Fatal("retry:", retryErr, "deletion:", deleteErr)
		}
		_, status := r.activeRun(t)
		if status != "PROCESSING_FAILED" || r.count(t, "trading_normalization_runs WHERE status IN ('DISPATCH_PENDING','SUBMITTED')") != 0 ||
			r.count(t, "trading_normalization_dispatches WHERE status='PENDING'") != 0 {
			t.Fatal("a Run may still read the deleted file:", status)
		}
	})
}

func TestImportRetryWaitsForAMemberRevocation(t *testing.T) {
	r := newRetryRig(t)
	before := r.rows(t)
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
		_, err := r.retry(r.ctx, r.retryCommand("retry-race"))
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("a retry did not wait for the Member row: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(r.ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, importretry.ErrAuthorityDenied) {
		t.Fatal(err)
	}
	if !stdmaps.Equal(before, r.rows(t)) {
		t.Fatal("a refused retry changed a row or kept its key")
	}
}
