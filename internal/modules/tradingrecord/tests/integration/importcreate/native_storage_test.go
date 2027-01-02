package importcreate_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/testsupport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/accountbook"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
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

func TestImportPinMigrationKeepsTheSessionsOfCoreAndFreezesItsRecords(t *testing.T) {
	db := accountbook.Open(t)
	ctx := t.Context()
	exec := func(sql string) error {
		_, err := db.Pool.Exec(ctx, sql)
		return err
	}
	if err := exec(importSchema); err != nil {
		t.Fatal(err)
	}
	const session = `INSERT INTO trading_import_sessions(id,trading_book_id,owner_member_id,source_timezone,review_timezone,
declared_position_mode,data_policy_version,retention_policy,masking_policy_version,evidence_retention,deletion_policy_version,
version_set_json,status,created_at,updated_at%s) SELECT %d,id,owner_member_id,'UTC','UTC','ONE_WAY','D','R','M','BOOK_LIFECYCLE','P',
'{}','RECEIVED',now(),now()%s FROM trading_books WHERE id=9223372036854775807`
	if err := exec(fmt.Sprintf(session, "", 1, "")); err != nil {
		t.Fatal(err)
	}

	postgres.InstallMigration(t, ctx, db.Pool, "tradingrecord/0013_import_pin_origins.sql")

	var kept bool
	if err := db.Pool.QueryRow(ctx, `SELECT native_pin_origin_id IS NULL FROM trading_import_sessions WHERE id=1`).
		Scan(&kept); err != nil || !kept {
		t.Fatal("a Session of Core was marked as native", err)
	}
	const archive = `INSERT INTO trading_import_pin_artifacts VALUES (encode(sha256('pin'),'hex'),'pin',3);`
	const origin = `INSERT INTO trading_import_pin_origins SELECT s.id,s.owner_member_id,'TRADING_IMPORT_NORMALIZATION_PIN_HASH_V1',
a.content_sha256,'profile',a.content_sha256,'terms',a.content_sha256 FROM trading_import_sessions s, trading_import_pin_artifacts a WHERE s.id=2;`
	native := fmt.Sprintf(session, ",native_pin_origin_id", 2, ",2")
	if err := exec(native); err == nil {
		t.Fatal("a native Session was committed without its origin")
	}
	if err := exec(archive + native + ";" + origin); err != nil {
		t.Fatal(err)
	}

	for name, sql := range map[string]string{
		"origin of another Session": `UPDATE trading_import_sessions SET native_pin_origin_id=2 WHERE id=1`,
		"changed origin":            `UPDATE trading_import_pin_origins SET profile_id='other'`,
		"changed archive":           `UPDATE trading_import_pin_artifacts SET content_sha256=encode(sha256('new'),'hex'),content_bytes='new'`,
		"archive in use removed":    `DELETE FROM trading_import_pin_artifacts`,
		"origin in use removed":     `DELETE FROM trading_import_pin_origins`,
		"wrong digest":              `INSERT INTO trading_import_pin_artifacts VALUES (repeat('0',64),'pin',3)`,
	} {
		if err := exec(sql); err == nil {
			t.Errorf("accepted: %s", name)
		}
	}
	if err := exec(`BEGIN; DELETE FROM trading_import_pin_origins; DELETE FROM trading_import_sessions WHERE id=2; COMMIT`); err != nil {
		t.Fatal("a Session could not be removed with its origin", err)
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
			result, err := h.application(t, hook, nil)(h.ctx, request())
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
	if result, err := h.application(t, func() error { return command.ErrUnavailable }, nil)(h.ctx, cmd); err == nil || result.SessionID != "" {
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
			sql := map[string]string{
				"input":          "UPDATE trading_import_sessions SET source_timezone='UTC'",
				"origin-removed": "DELETE FROM trading_import_pin_origins",
				"parent-blocked": "UPDATE trading_books SET status='DELETION_PENDING',deletion_generation=1 WHERE id=9223372036854775807",
			}[change]
			var changed bool
			create := h.wrappedApplication(t, func(
				ctx context.Context, scope *database.Scope, store testsupport.CreationStore,
			) testsupport.CreationStore {
				return hookedStore{CreationStore: store, hook: func() error {
					rows, err := scope.Exec(ctx, h.pool, sql)
					changed = err == nil && rows == 1
					return err
				}}
			}, nil)
			_, err := create(h.ctx, request())
			if !changed {
				t.Fatalf("binding was not changed before completion: %v", err)
			}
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
	_, err = h.pool.Exec(h.ctx, `ALTER TABLE trading_import_pin_artifacts DROP CONSTRAINT trading_import_pin_artifacts_digest;
DROP TRIGGER trading_import_pin_artifacts_immutable ON trading_import_pin_artifacts;`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.pool.Exec(h.ctx, `UPDATE trading_import_pin_artifacts SET content_bytes='not-executable'::bytea,byte_count=14
WHERE content_sha256=$1`, profile("TRADING_DATA_POLICY_V1").Origin.TermsSHA256)
	if err != nil {
		t.Fatal(err)
	}
	create := h.creator(t, func(o *importing.CreationOptions) {
		o.ResolvePins = func(context.Context, *string) (command.PinProfile, error) {
			t.Error("receipt consulted current provider")
			return command.PinProfile{}, command.ErrUnavailable
		}
	})
	if result, err := create(h.ctx, request()); err != nil || result != first {
		t.Fatalf("receipt reading required execution terms: %v", err)
	}
}

// otherSelectionStore inserts the Session of the use case with another prepared selection and keeps the
// store's own answer. S and R are the store's Session and receipt, which tests outside Import cannot name.
type otherSelectionStore[S, R any] struct {
	testsupport.CreationStore
	insert   func(context.Context, S, testsupport.PreparedPins) (R, error)
	prepared testsupport.PreparedPins
	answer   *error
}

func (s otherSelectionStore[S, R]) Insert(ctx context.Context, session S, _ testsupport.PreparedPins) (R, error) {
	receipt, err := s.insert(ctx, session, s.prepared)
	*s.answer = err
	return receipt, err
}

func withOtherSelection[S, R any](
	store testsupport.CreationStore, insert func(context.Context, S, testsupport.PreparedPins) (R, error),
	prepared testsupport.PreparedPins, answer *error,
) otherSelectionStore[S, R] {
	return otherSelectionStore[S, R]{CreationStore: store, insert: insert, prepared: prepared, answer: answer}
}

func TestInsertRejectsDomainPolicyThatDiffersFromPreparedSelection(t *testing.T) {
	h := setup(t)
	other := preparation(t, profile("OTHER_POLICY"))
	var inserted error
	create := h.wrappedApplication(t, func(
		_ context.Context, _ *database.Scope, store testsupport.CreationStore,
	) testsupport.CreationStore {
		return withOtherSelection(store, store.Insert, other, &inserted)
	}, nil)
	// The use case checks the receipt too, so the store's own answer is asserted.
	if _, err := create(h.ctx, request()); err == nil || !errors.Is(inserted, command.ErrIntegrity) {
		t.Fatalf("mismatched Domain/selection accepted: insert=%v create=%v", inserted, err)
	}
	nativeCounts(t, h, 0, 0)
}

func TestArchiveAdoptionChecksExistingBytesAndDoesNotOverwriteCorruption(t *testing.T) {
	h := setup(t)
	if _, err := h.pool.Exec(h.ctx, `ALTER TABLE trading_import_pin_artifacts DROP CONSTRAINT trading_import_pin_artifacts_digest`); err != nil {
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
