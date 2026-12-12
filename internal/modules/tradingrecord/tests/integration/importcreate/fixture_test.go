package importcreate_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/importpins"
	adapter "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing"
	app "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/accountbook"
)

const owner int64 = 9007199254740993

const bookID int64 = 9223372036854775807

var instant = time.Date(2026, 11, 19, 12, 0, 0, 123456789, time.UTC)

type harness struct {
	ctx        context.Context
	pool       *pgxpool.Pool
	other      *pgxpool.Pool
	runner     *database.Runner
	ids        atomic.Int64
	selected   atomic.Int64
	authorized atomic.Int64
}

func setup(t *testing.T) *harness {
	t.Helper()
	db := accountbook.Open(t)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	t.Cleanup(cancel)
	accountbook.InstallAccountControls(t, ctx, db.Pool, "../../../../../../migrations/tradingrecord/0003_account_controls.sql")
	_, err := db.Pool.Exec(ctx, importSchema)
	if err != nil {
		t.Fatal("Import fixture setup failed")
	}

	runner, err := database.NewRunner(db.Pool, database.Options{
		CleanupTimeout: 3 * time.Second,
		ObserveCleanup: func(error) { t.Error("cleanup failed") },
	})
	if err != nil {
		t.Fatal(err)
	}

	h := &harness{
		ctx:    ctx,
		pool:   db.Pool,
		other:  db.Other,
		runner: runner,
	}
	h.ids.Store(9007199254741100)
	return h
}

func request() command.Command {
	return command.Command{
		OwnerID:              "9007199254740993",
		BookID:               "9223372036854775807",
		Key:                  "request-1",
		SourceTimezone:       "Asia/Seoul",
		ReviewTimezone:       "America/New_York",
		DeclaredPositionMode: "ONE_WAY",
	}
}

// Synthetic metadata: selection models a trusted provider; no registry/hash approval is asserted.
func profile(policy string) tradingrecord.ImportPinProfile {
	read := func(name string) []byte {
		raw, err := os.ReadFile("../../../../../../scripts/testdata/import-pin-supply/" + name + ".json")
		if err != nil {
			panic("synthetic fixture unavailable")
		}
		return raw
	}
	decode := func(raw []byte) map[string]any {
		var value map[string]any
		if json.Unmarshal(raw, &value) != nil {
			panic("synthetic fixture invalid")
		}
		return value
	}
	encode := func(value any) string {
		raw, err := json.Marshal(value)
		if err != nil {
			panic("synthetic fixture encoding failed")
		}
		return string(raw)
	}
	digest := func(raw string) string {
		hash := sha256.Sum256([]byte(raw))
		return hex.EncodeToString(hash[:])
	}
	manifest, evidence := decode(read("manifest")), decode(read("evidence"))
	terms := string(read("terms"))
	selected := manifest["profiles"].([]any)[0].(map[string]any)
	p := selected["policy"].(map[string]any)
	p["dataPolicyVersion"] = policy
	profileID := "synthetic-profile-" + policy
	selected["profileID"] = profileID
	manifest["manifestID"] = "synthetic-manifest-" + policy
	manifest["defaultProfileID"] = profileID
	manifest["policyBindings"] = map[string]string{policy: profileID}
	evidence["evidenceID"], evidence["profileID"], evidence["policy"] = "synthetic-evidence-"+policy, profileID, p
	evidence["termsSnapshot"].(map[string]any)["sha256"] = digest(terms)
	evidenceRaw := encode(evidence)
	selected["approvalEvidenceSha256"] = digest(evidenceRaw)
	manifestRaw := encode(manifest)
	return tradingrecord.ImportPinProfile{
		DataPolicyVersion: policy, RetentionPolicy: p["retentionPolicy"].(string),
		MaskingPolicyVersion: p["maskingPolicyVersion"].(string), EvidenceRetention: p["evidenceRetention"].(string),
		DeletionPolicyVersion: p["deletionPolicyVersion"].(string), VersionSetJSON: selected["versionSetJSON"].(string),
		ManifestJSON: manifestRaw, ApprovalEvidenceJSON: evidenceRaw, TermsSnapshotJSON: terms,
		Origin: tradingrecord.ImportPinOrigin{
			HashRule: pinport.NativeHashRule, ProfileID: profileID, ManifestSHA256: digest(manifestRaw),
			EvidenceSHA256: digest(evidenceRaw), TermsID: decode([]byte(terms))["snapshotID"].(string), TermsSHA256: digest(terms),
		},
	}
}

func selection(t *testing.T, p tradingrecord.ImportPinProfile) pinport.Selection {
	t.Helper()
	v, err := importpins.Decode(importing.Policy{
		DataPolicyVersion:     p.DataPolicyVersion,
		RetentionPolicy:       p.RetentionPolicy,
		MaskingPolicyVersion:  p.MaskingPolicyVersion,
		EvidenceRetention:     p.EvidenceRetention,
		DeletionPolicyVersion: p.DeletionPolicyVersion,
	}, p.VersionSetJSON)
	if err != nil {
		t.Fatal(err)
	}

	return v
}

func (h *harness) options(t *testing.T) tradingrecord.ImportCreationOptions {
	t.Helper()
	return tradingrecord.ImportCreationOptions{
		NextID:             func(context.Context) (int64, error) { return h.ids.Add(1), nil },
		ReplayProbeTimeout: 5 * time.Second,
		Now:                func() time.Time { return instant },
		AuthorizeOwner: func(ctx context.Context, id string) error {
			h.authorized.Add(1)
			return nil
		},
		ResolvePins: func(ctx context.Context, requested *string) (tradingrecord.ImportPinProfile, error) {
			h.selected.Add(1)
			if requested != nil && *requested != "TRADING_DATA_POLICY_V1" {
				return tradingrecord.ImportPinProfile{}, command.ErrVersionUnavailable
			}

			return profile("TRADING_DATA_POLICY_V1"), nil
		},
	}
}

func (h *harness) creator(t *testing.T, change func(*tradingrecord.ImportCreationOptions)) func(context.Context, command.Command) (command.Result, error) {
	t.Helper()
	m, err := tradingrecord.New(h.pool)
	if err != nil {
		t.Fatal(err)
	}

	opts := h.options(t)
	if change != nil {
		change(&opts)
	}

	fn, err := m.NewImportCreator(h.runner, opts)
	if err != nil {
		t.Fatal(err)
	}

	return fn
}

type hookedStore struct {
	persistence.ImportCreationStore
	hook func() error
}

func (s hookedStore) Complete(
	ctx context.Context,
	o account.OwnerID,
	key string,
	id importing.ID,
	fp string,
) error {
	if err := s.hook(); err != nil {
		return err
	}

	return s.ImportCreationStore.Complete(ctx, o, key, id, fp)
}

func (h *harness) application(t *testing.T, hook func() error, after func() error) *app.Service {
	t.Helper()
	run := func(ctx context.Context, fn func(context.Context, persistence.ImportCreationStore) error) error {
		err := h.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			var store persistence.ImportCreationStore = adapter.New(h.pool, scope)
			if hook != nil {
				store = hookedStore{ImportCreationStore: store, hook: hook}
			}

			return fn(ctx, store)
		})
		if err == nil && after != nil {
			return after()
		}

		return err
	}
	s, err := app.New(
		run,
		func(context.Context, *string) (pinport.PreparedSelection, error) {
			h.selected.Add(1)
			return preparation(t, profile("TRADING_DATA_POLICY_V1")), nil
		},
		func(context.Context) (importing.ID, error) { return importing.ID(h.ids.Add(1)), nil },
		func() time.Time { return instant },
		func(context.Context, account.OwnerID) error { return nil },
		5*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func count(t *testing.T, h *harness, table string) int {
	t.Helper()
	var n int
	// Test-only allowlist; table names never come from a product request.
	if table != "trading_import_sessions" && table != "trading_idempotency" && table != "trading_import_pin_origins" && table != "trading_import_pin_artifacts" {
		t.Fatal("unexpected fixture table")
	}

	if err := h.pool.QueryRow(h.ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal(err)
	}

	return n
}

func preparation(t *testing.T, p tradingrecord.ImportPinProfile) pinport.PreparedSelection {
	t.Helper()
	values, err := pinport.NewPinnedValues(selection(t, p))
	if err != nil {
		t.Fatal(err)
	}
	a, err := pinport.NewArchiveInputs([]byte(p.ManifestJSON), []byte(p.ApprovalEvidenceJSON), []byte(p.TermsSnapshotJSON))
	if err != nil {
		t.Fatal(err)
	}
	o := p.Origin
	prepared, err := importpins.BindNative(values, pinport.NativeOrigin{
		HashRule: o.HashRule, ManifestSHA256: o.ManifestSHA256, ProfileID: o.ProfileID,
		EvidenceSHA256: o.EvidenceSHA256, TermsID: o.TermsID, TermsSHA256: o.TermsSHA256,
	}, a)
	if err != nil {
		t.Fatal(err)
	}
	return prepared
}
