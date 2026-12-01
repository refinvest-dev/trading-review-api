package importcreate_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	adapter "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func admissionSetup(t *testing.T) *harness {
	t.Helper()
	h := setup(t)
	_, err := h.pool.Exec(h.ctx, `
CREATE TABLE auth_member_access(member_id bigint PRIMARY KEY REFERENCES members(id), allowed boolean NOT NULL, revision bigint NOT NULL);
INSERT INTO auth_member_access SELECT id,true,1 FROM members;
CREATE FUNCTION lock_trading_import_create_member(target bigint, approved bigint) RETURNS boolean
LANGUAGE SQL VOLATILE SECURITY DEFINER SET search_path=pg_catalog,pg_temp
RETURN (SELECT CASE WHEN NOT allowed THEN false WHEN revision=approved THEN true ELSE NULL END
        FROM auth_member_access WHERE member_id=target FOR SHARE);
REVOKE ALL ON FUNCTION lock_trading_import_create_member(bigint,bigint) FROM PUBLIC;
ALTER TABLE trading_import_sessions ADD COLUMN validation_started_at timestamptz,
 ADD COLUMN failure_code text,ADD COLUMN failure_retryable boolean,ADD COLUMN failure_user_action text,
 ADD COLUMN failure_occurred_at timestamptz,ADD COLUMN created_ledger_revision_id uuid;
CREATE TABLE trading_source_artifacts(id bigint PRIMARY KEY,import_session_id bigint NOT NULL REFERENCES trading_import_sessions(id),
 artifact_role text NOT NULL,filename text,content_type text NOT NULL,byte_size bigint NOT NULL,content_sha256 char(64) NOT NULL,
 dialect_candidate text NOT NULL,retention_status text NOT NULL,raw_expires_at timestamptz NOT NULL,uploaded_at timestamptz NOT NULL,
 deleted_at timestamptz,object_key text,wrapped_dek bytea,key_version text,UNIQUE(import_session_id,artifact_role));
CREATE TABLE trading_ledger_revisions(id uuid PRIMARY KEY,import_session_id bigint NOT NULL REFERENCES trading_import_sessions(id),
 trading_book_id bigint NOT NULL REFERENCES trading_books(id),quality_report_json jsonb NOT NULL,capability_json jsonb NOT NULL,
 published_at timestamptz NOT NULL);`)
	if err != nil {
		t.Fatal("could not prepare isolated admission schema", err)
	}
	return h
}

func (h *harness) admission(t *testing.T, modify func(*tradingrecord.ImportAdmissionOptions)) command.Admit {
	t.Helper()
	module, err := tradingrecord.New(h.pool)
	if err != nil {
		t.Fatal(err)
	}
	base := h.options(t)
	options := tradingrecord.ImportAdmissionOptions{
		NextID: base.NextID, Now: base.Now, ResolvePins: base.ResolvePins, ReplayProbeTimeout: base.ReplayProbeTimeout,
	}
	if modify != nil {
		modify(&options)
	}
	admit, err := module.NewImportAdmission(h.runner, options)
	if err != nil {
		t.Fatal(err)
	}
	return admit
}

func TestImportAdmissionMemberLockSerializesAgainstRevocation(t *testing.T) {
	h := admissionSetup(t)
	err := h.runner.Run(h.ctx, func(ctx context.Context, scope *database.Scope) error {
		if err := adapter.LockMember(ctx, h.pool, scope, owner, 1); err != nil {
			return err
		}

		var id int64
		err := h.other.QueryRow(h.ctx, `SELECT member_id FROM auth_member_access WHERE member_id=$1 FOR UPDATE NOWAIT`, owner).Scan(&id)
		var postgres *pgconn.PgError
		if !errors.As(err, &postgres) || postgres.Code != "55P03" {
			t.Fatal("revocation writer could lock the Member before the current transaction ended", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.other.Exec(h.ctx, `UPDATE auth_member_access SET allowed=false,revision=2 WHERE member_id=$1`, owner); err != nil {
		t.Fatal("Member lock not released at commit", err)
	}
}

func TestImportAdmissionRejectsMemberChangesInTheFinalTransaction(t *testing.T) {
	h := admissionSetup(t)
	admit := h.admission(t, func(options *tradingrecord.ImportAdmissionOptions) {
		resolve := options.ResolvePins
		options.ResolvePins = func(ctx context.Context, requested *string) (command.PinProfile, error) {
			if _, err := h.other.Exec(ctx, `UPDATE auth_member_access SET revision=revision+1 WHERE member_id=$1`, owner); err != nil {
				return command.PinProfile{}, err
			}
			return resolve(ctx, requested)
		}
	})
	if _, err := admit(h.ctx, request(), 0); !errors.Is(err, command.ErrAuthorityUnavailable) {
		t.Fatal("invalid revision", err)
	}
	if _, err := admit(h.ctx, request(), 1); !errors.Is(err, command.ErrAuthorityUnavailable) {
		t.Fatal("final transaction accepted a stale revision", err)
	}
	if h.selected.Load() != 1 || count(t, h, "trading_import_sessions") != 0 || count(t, h, "trading_idempotency") != 0 {
		t.Fatal("stale approval changed Session or mapping")
	}

	if _, err := h.pool.Exec(h.ctx, `UPDATE auth_member_access SET allowed=false,revision=3 WHERE member_id=$1`, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := admit(h.ctx, request(), 2); !errors.Is(err, command.ErrAuthorityDenied) || h.selected.Load() != 1 {
		t.Fatal("Member denial did not stop preparation", err)
	}
}

func TestImportAdmissionPostCommitDenialPreservesReceiptAndCurrentReplay(t *testing.T) {
	h := admissionSetup(t)
	calls := 0
	admit := h.admission(t, func(options *tradingrecord.ImportAdmissionOptions) {
		options.Now = func() time.Time {
			calls++
			if calls == 2 {
				if _, err := h.other.Exec(h.ctx, `UPDATE auth_member_access SET allowed=false,revision=2 WHERE member_id=$1`, owner); err != nil {
					t.Fatal(err)
				}
			}
			return instant
		}
	})
	if _, err := admit(h.ctx, request(), 1); !errors.Is(err, command.ErrAuthorityDenied) || errors.Is(err, command.ErrOutcomeUnknown) {
		t.Fatal("committed result should fail the current response authority check", err)
	}
	if count(t, h, "trading_import_sessions") != 1 || count(t, h, "trading_idempotency") != 1 {
		t.Fatal("post-commit exception changed admission")
	}
	if _, err := h.pool.Exec(h.ctx, `UPDATE auth_member_access SET allowed=true,revision=3 WHERE member_id=$1`, owner); err != nil {
		t.Fatal(err)
	}
	admit = h.admission(t, func(options *tradingrecord.ImportAdmissionOptions) {
		options.ResolvePins = func(context.Context, *string) (command.PinProfile, error) {
			t.Fatal("known replay requested new pin approval")
			return command.PinProfile{}, command.ErrUnavailable
		}
	})
	view, err := admit(h.ctx, request(), 3)
	if err != nil || view.ID != "9007199254741101" || view.Status != "RECEIVED" || view.TradingBookID != request().BookID ||
		view.Artifacts == nil || len(view.Artifacts) != 0 || len(view.MissingArtifactRoles) != 2 || view.CanValidate || len(view.Versions) == 0 {
		t.Fatal("replay did not return the original current Session", err)
	}

	if _, err := h.pool.Exec(h.ctx, `UPDATE trading_import_sessions SET status='VALIDATING',validation_started_at=created_at`); err != nil {
		t.Fatal(err)
	}
	progressed, err := admit(h.ctx, request(), 3)
	if err != nil || progressed.ID != view.ID || progressed.Status != "VALIDATING" || progressed.ValidationStartedAt == nil {
		t.Fatal("replay returned a stale Session view", err)
	}
	if _, err := h.pool.Exec(h.ctx, `UPDATE trading_import_sessions SET deletion_pending=true`); err != nil {
		t.Fatal(err)
	}
	if _, err := admit(h.ctx, request(), 3); !errors.Is(err, command.ErrDeleted) {
		t.Fatal("deleted Session exposed by replay", err)
	}
}

func TestImportSessionReaderProjectsStoredAcceptedSessionAndRawDeletion(t *testing.T) {
	h := admissionSetup(t)
	pins := profile("TRADING_DATA_POLICY_V1")
	const session = 700
	_, err := h.pool.Exec(h.ctx, `INSERT INTO trading_import_sessions
(id,trading_book_id,owner_member_id,source_timezone,review_timezone,declared_position_mode,data_policy_version,
 retention_policy,masking_policy_version,evidence_retention,deletion_policy_version,version_set_json,status,created_at,updated_at)
VALUES($1,$2,$3,'UTC','Asia/Seoul','ONE_WAY',$4,$5,$6,'BOOK_LIFECYCLE',$7,$8,'ACCEPTED',$9,$9)`,
		session, bookID, owner, pins.DataPolicyVersion, pins.RetentionPolicy, pins.MaskingPolicyVersion, pins.DeletionPolicyVersion, pins.VersionSetJSON, instant)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.pool.Exec(h.ctx, `
INSERT INTO trading_ledger_revisions VALUES('12345678-1234-4234-8234-123456789012',700,9223372036854775807,
 '{"qualityStatus":"ACCEPTABLE","rowCountsByArtifactRole":{},"ignoredNonTradingRowCounts":{},"validationIssues":[],"reconciliationStatusCounts":{},"excludedReasonCounts":{}}',
 '["EXECUTION_ORIGIN_KNOWN"]','2026-11-19T13:00:00Z');
UPDATE trading_import_sessions SET created_ledger_revision_id='12345678-1234-4234-8234-123456789012',deletion_generation=2 WHERE id=700;
INSERT INTO trading_source_artifacts VALUES(701,700,'TRADE_HISTORY',NULL,'text/csv',10,repeat('a',64),'AUTO','DELETED',
 '2026-11-19T13:00:00Z','2026-11-19T12:30:00Z','2026-11-19T13:30:00Z',NULL,NULL,NULL);`)
	if err != nil {
		t.Fatal(err)
	}
	get := h.getSession(t)
	input := importsession.Query{OwnerID: request().OwnerID, SessionID: "700"}
	current, err := get(h.ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	err = h.runner.Run(h.ctx, func(ctx context.Context, scope *database.Scope) error {
		if err := adapter.LockMember(ctx, h.pool, scope, owner, 1); err != nil {
			return err
		}
		view, err := adapter.NewSessionReader(h.pool, scope).GetForBook(ctx, owner, bookID, session, instant)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(view, current) {
			t.Fatal("GET and the post-Create projection differ for the same Session")
		}
		if view.Status != "ACCEPTED" || view.CreatedLedgerRevisionID == nil || view.CompletedAt == nil ||
			string(view.Versions) != pins.VersionSetJSON || len(view.QualitySummary) == 0 ||
			len(view.Artifacts) != 1 || view.Artifacts[0].RawReparseAvailable || view.Artifacts[0].DeletedAt == nil ||
			len(view.MissingArtifactRoles) != 2 || view.MissingArtifactRoles[0] != "POSITION_HISTORY" {
			t.Fatal("stored full Session projection lost metadata or granted deleted raw access")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := h.pool.Exec(h.ctx, `UPDATE trading_import_sessions SET created_ledger_revision_id=NULL WHERE id=700`); err != nil {
		t.Fatal(err)
	}
	if _, err := get(h.ctx, input); !errors.Is(err, importsession.ErrIntegrity) {
		t.Fatal("GET returned ACCEPTED without its own publication or hid the integrity error", err)
	}
}
