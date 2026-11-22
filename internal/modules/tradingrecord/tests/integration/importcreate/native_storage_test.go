package importcreate_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	adapter "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func nativeCounts(t *testing.T, h *harness, sessions, artifacts int) {
	t.Helper()
	for _, table := range []string{"trading_import_sessions", "trading_import_pin_origins", "trading_idempotency"} {
		if n := count(t, h, table); n != sessions {
			t.Fatalf("%s count=%d, want %d", table, n, sessions)
		}
	}
	if n := count(t, h, "trading_import_pin_artifacts"); n != artifacts {
		t.Fatalf("archive count=%d, want %d", n, artifacts)
	}
}

func TestNativeAdmissionOriginArchiveAndMappingUseOneActualTx(t *testing.T) {
	h := setup(t)
	result, err := h.creator(t, nil)(h.ctx, request())
	if err != nil {
		t.Fatal(err)
	}
	nativeCounts(t, h, 1, 3)
	var same bool
	err = h.other.QueryRow(h.ctx, `
SELECT s.native_pin_origin_id=s.id AND s.txid=o.txid AND s.txid=i.txid
 AND NOT EXISTS(SELECT 1 FROM trading_import_pin_artifacts a WHERE a.txid<>s.txid)
FROM trading_import_sessions s
JOIN trading_import_pin_origins o ON (o.session_id,o.owner_member_id)=(s.id,s.owner_member_id)
JOIN trading_idempotency i ON i.resource_id=s.id
WHERE s.id=$1::bigint`, result.SessionID).Scan(&same)
	if err != nil || !same {
		t.Fatalf("native data did not share the business transaction: %v", err)
	}
	p := profile("TRADING_DATA_POLICY_V1")
	for digest, expected := range map[string]string{
		p.Origin.ManifestSHA256: p.ManifestJSON, p.Origin.EvidenceSHA256: p.ApprovalEvidenceJSON,
		p.Origin.TermsSHA256: p.TermsSnapshotJSON,
	} {
		var raw []byte
		var size int64
		if err := h.other.QueryRow(h.ctx, `SELECT content_bytes,byte_count FROM trading_import_pin_artifacts WHERE content_sha256=$1`, digest).Scan(&raw, &size); err != nil ||
			string(raw) != expected || size != int64(len(expected)) {
			t.Fatalf("archive bytes changed: %v", err)
		}
	}
}

func TestNativeAdmissionArchiveOriginAndCommitFailuresRollBackEverything(t *testing.T) {
	for _, stage := range []string{"archive", "session", "origin", "complete", "deferred-commit"} {
		t.Run(stage, func(t *testing.T) {
			h := setup(t)
			var hook func() error
			if stage == "complete" {
				hook = func() error { return command.ErrUnavailable }
			} else if stage == "deferred-commit" {
				if _, err := h.pool.Exec(h.ctx, `ALTER TABLE trading_import_sessions ADD CONSTRAINT native_fail_commit
FOREIGN KEY(id) REFERENCES members(id) DEFERRABLE INITIALLY DEFERRED`); err != nil {
					t.Fatal(err)
				}
			} else {
				table := map[string]string{"archive": "trading_import_pin_artifacts", "session": "trading_import_sessions", "origin": "trading_import_pin_origins"}[stage]
				// Static test-only table selection in the unique owned fixture schema.
				_, err := h.pool.Exec(h.ctx, `CREATE FUNCTION fail_native_step() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'synthetic native checkpoint' USING ERRCODE='23514'; END $$;
CREATE TRIGGER fail_native_step AFTER INSERT ON `+table+` FOR EACH ROW EXECUTE FUNCTION fail_native_step()`)
				if err != nil {
					t.Fatal(err)
				}
			}
			result, err := h.application(t, hook, nil).Execute(h.ctx, request())
			if err == nil || result.SessionID != "" || errors.Is(err, database.ErrCommitUnknown) {
				t.Fatalf("known failure exposed result/UNKNOWN: %v", err)
			}
			nativeCounts(t, h, 0, 0)
		})
	}
}

func TestNativeSharedArchivesSurviveFailedNewBinding(t *testing.T) {
	h := setup(t)
	first, err := h.creator(t, nil)(h.ctx, request())
	if err != nil {
		t.Fatal(err)
	}
	cmd := request()
	cmd.Key = "failed-second-binding"
	if result, err := h.application(t, func() error { return command.ErrUnavailable }, nil).Execute(h.ctx, cmd); err == nil || result.SessionID != "" {
		t.Fatal("injected new binding failure was ignored")
	}
	nativeCounts(t, h, 1, 3)
	if replay, err := h.creator(t, nil)(h.ctx, request()); err != nil || replay != first {
		t.Fatalf("rollback changed another committed binding: %v", err)
	}
}

func TestCompleteRequiresUnchangedNativeBindingAndCurrentParent(t *testing.T) {
	for _, change := range []string{"input", "origin-removed", "parent-blocked"} {
		t.Run(change, func(t *testing.T) {
			h := setup(t)
			err := h.runner.Run(h.ctx, func(ctx context.Context, scope *database.Scope) error {
				store := adapter.New(h.pool, scope)
				if _, err := store.AcquireFence(ctx, account.OwnerID(owner), "binding"); err != nil {
					return err
				}
				parent, err := store.LoadParentByBookID(ctx, account.OwnerID(owner), 9223372036854775807)
				if err != nil {
					return err
				}
				prepared := preparation(t, profile("TRADING_DATA_POLICY_V1"))
				session, err := importing.New(parent, importing.NewParams{
					ID: 9007199254741200, SourceTimezone: "Asia/Seoul", ReviewTimezone: "UTC", DeclaredPositionMode: "ONE_WAY",
					Policy: prepared.Pins().Policy(), Versions: prepared.Pins().Versions(),
				}, instant)
				if err != nil {
					return err
				}
				if _, err := store.Insert(ctx, session, prepared); err != nil {
					return err
				}
				sql := map[string]string{
					"input":          "UPDATE trading_import_sessions SET source_timezone='UTC'",
					"origin-removed": "DELETE FROM trading_import_pin_origins",
					"parent-blocked": "UPDATE trading_books SET status='DELETION_PENDING',deletion_generation=1 WHERE id=9223372036854775807",
				}[change]
				if _, err := scope.Exec(ctx, h.pool, sql); err != nil {
					return err
				}
				return store.Complete(ctx, account.OwnerID(owner), "binding", 9007199254741200, strings.Repeat("a", 64))
			})
			want := command.ErrIntegrity
			if change == "parent-blocked" {
				want = command.ErrDeleted
			}
			if !errors.Is(err, want) {
				t.Fatalf("changed binding/guard completed: %v", err)
			}
			nativeCounts(t, h, 0, 0)
		})
	}
}

func TestUnknownNullOriginIsNotAutomaticallyLegacyOrRepinned(t *testing.T) {
	h := setup(t)
	first, err := h.creator(t, nil)(h.ctx, request())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.pool.Exec(h.ctx, `BEGIN;
UPDATE trading_import_sessions SET native_pin_origin_id=NULL;
DELETE FROM trading_import_pin_origins;
COMMIT;`); err != nil {
		t.Fatal(err)
	}
	before := h.selected.Load()
	if result, err := h.creator(t, nil)(h.ctx, request()); !errors.Is(err, command.ErrIntegrity) || result.SessionID != "" {
		t.Fatalf("unproven null marker was treated as legacy/new: %v", err)
	}
	if h.selected.Load() != before || count(t, h, "trading_import_sessions") != 1 || first.SessionID == "" {
		t.Fatal("unknown source invoked provider or rewrote a session")
	}
}

func TestNativeReceiptReplayIgnoresExecutionTermsPayloadCorruption(t *testing.T) {
	h := setup(t)
	first, err := h.creator(t, nil)(h.ctx, request())
	if err != nil {
		t.Fatal(err)
	}
	// Only this disposable schema: simulate unavailable/corrupt execution bytes.
	_, err = h.pool.Exec(h.ctx, `ALTER TABLE trading_import_pin_artifacts DROP CONSTRAINT pin_artifact_digest;
DROP TRIGGER pin_artifact_immutable ON trading_import_pin_artifacts;`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.pool.Exec(h.ctx, `UPDATE trading_import_pin_artifacts SET content_bytes='not-executable'::bytea,byte_count=14
WHERE content_sha256=$1`, profile("TRADING_DATA_POLICY_V1").Origin.TermsSHA256)
	if err != nil {
		t.Fatal(err)
	}
	create := h.creator(t, func(o *tradingrecord.ImportCreationOptions) {
		o.ResolvePins = func(context.Context, *string) (tradingrecord.ImportPinProfile, error) {
			t.Error("receipt consulted current provider")
			return tradingrecord.ImportPinProfile{}, command.ErrUnavailable
		}
	})
	if result, err := create(h.ctx, request()); err != nil || result != first {
		t.Fatalf("receipt reading required execution terms: %v", err)
	}
}

func TestInsertRejectsDomainPolicyThatDiffersFromPreparedSelection(t *testing.T) {
	h := setup(t)
	err := h.runner.Run(h.ctx, func(ctx context.Context, scope *database.Scope) error {
		store := adapter.New(h.pool, scope)
		if _, err := store.AcquireFence(ctx, account.OwnerID(owner), "mismatch"); err != nil {
			return err
		}
		parent, err := store.LoadParentByBookID(ctx, account.OwnerID(owner), 9223372036854775807)
		if err != nil {
			return err
		}
		prepared := preparation(t, profile("TRADING_DATA_POLICY_V1"))
		policy := prepared.Pins().Policy()
		policy.DataPolicyVersion = "OTHER_POLICY"
		session, err := importing.New(parent, importing.NewParams{
			ID: 9007199254741200, SourceTimezone: "Asia/Seoul", ReviewTimezone: "UTC", DeclaredPositionMode: "ONE_WAY",
			Policy: policy, Versions: prepared.Pins().Versions(),
		}, instant)
		if err != nil {
			return err
		}
		_, err = store.Insert(ctx, session, prepared)
		return err
	})
	if !errors.Is(err, command.ErrIntegrity) {
		t.Fatalf("mismatched Domain/selection accepted: %v", err)
	}
	nativeCounts(t, h, 0, 0)
}

func TestArchiveAdoptionChecksExistingBytesAndDoesNotOverwriteCorruption(t *testing.T) {
	h := setup(t)
	if _, err := h.pool.Exec(h.ctx, `ALTER TABLE trading_import_pin_artifacts DROP CONSTRAINT pin_artifact_digest`); err != nil {
		t.Fatal(err)
	}
	digest := profile("TRADING_DATA_POLICY_V1").Origin.ManifestSHA256
	if _, err := h.pool.Exec(h.ctx, `INSERT INTO trading_import_pin_artifacts(content_sha256,content_bytes,byte_count) VALUES($1,'corrupt'::bytea,7)`, digest); err != nil {
		t.Fatal(err)
	}
	if result, err := h.creator(t, nil)(h.ctx, request()); err != command.ErrIntegrity || result.SessionID != "" {
		t.Fatalf("archive identity collision was adopted: %v", err)
	}
	nativeCounts(t, h, 0, 1)
	var raw string
	if err := h.pool.QueryRow(h.ctx, `SELECT convert_from(content_bytes,'UTF8') FROM trading_import_pin_artifacts WHERE content_sha256=$1`, digest).Scan(&raw); err != nil || raw != "corrupt" {
		t.Fatalf("failed binding overwrote existing archive: %v", err)
	}
}
