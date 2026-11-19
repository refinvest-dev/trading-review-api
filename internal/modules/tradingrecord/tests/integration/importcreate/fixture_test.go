package importcreate_test

import (
	"context"
	"encoding/json"
	"strings"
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
	_, err := db.Pool.Exec(ctx, `CREATE TABLE trading_idempotency(
owner_member_id bigint NOT NULL REFERENCES members(id),operation_id varchar(80) NOT NULL,request_key varchar(128) NOT NULL,
payload_fingerprint char(64) NOT NULL,resource_id bigint,created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
PRIMARY KEY(owner_member_id,operation_id,request_key));
CREATE TABLE trading_import_sessions(
id bigint PRIMARY KEY,trading_book_id bigint NOT NULL,owner_member_id bigint NOT NULL,
source_timezone varchar(100) NOT NULL,review_timezone varchar(100) NOT NULL,declared_position_mode varchar(20) NOT NULL CHECK(declared_position_mode='ONE_WAY'),
data_policy_version varchar(100) NOT NULL,retention_policy varchar(100) NOT NULL,masking_policy_version varchar(100) NOT NULL,
evidence_retention varchar(30) NOT NULL CHECK(evidence_retention='BOOK_LIFECYCLE'),deletion_policy_version varchar(100) NOT NULL,version_set_json text NOT NULL,
status varchar(20) NOT NULL CHECK(status IN('RECEIVED','VALIDATING','ACCEPTED','REJECTED','PROCESSING_FAILED')),
deletion_generation bigint NOT NULL DEFAULT 0 CHECK(deletion_generation>=0),deletion_pending boolean NOT NULL DEFAULT false,
created_at timestamptz NOT NULL,updated_at timestamptz NOT NULL,version bigint NOT NULL DEFAULT 0 CHECK(version>=0),
CONSTRAINT import_book_fk FOREIGN KEY(trading_book_id,owner_member_id) REFERENCES trading_books(id,owner_member_id),UNIQUE(id,owner_member_id));`)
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
	wire := map[string]any{
		"normalizer": map[string]any{
			"sourceDialectVersionsByArtifactRole": map[string]string{"TRADE_HISTORY": "TRADE_V1", "POSITION_HISTORY": "POSITION_V1"},
			"adapterVersion":                      "ADAPTER_V1",
			"normalizerVersion":                   "NORMALIZER_V1",
			"canonicalSchemaVersion":              "CANONICAL_V1",
			"implementationDigest":                "digest-normalizer-example",
			"versionSetHash":                      strings.Repeat("a", 64),
		},
		"reconstruction": map[string]any{
			"instrumentTermsVersionByInstrument": map[string]string{},
			"reconstructionPolicyVersion":        "RECONSTRUCTION_V1",
			"reconciliationVersion":              "RECONCILIATION_V1",
			"reviewUnitSchemaVersion":            "REVIEW_V1",
			"evidenceSchemaVersion":              "EVIDENCE_V1",
			"implementationDigest":               "digest-reconstruction-example",
			"versionSetHash":                     strings.Repeat("b", 64),
		},
		"versionSetHash": strings.Repeat("c", 64),
	}
	encoded, err := json.MarshalIndent(wire, "", "  ")
	if err != nil {
		panic(err)
	}

	return tradingrecord.ImportPinProfile{
		DataPolicyVersion:     policy,
		RetentionPolicy:       "TRADING_RETENTION_V1",
		MaskingPolicyVersion:  "SOURCE_EVIDENCE_MASK_V1",
		EvidenceRetention:     "BOOK_LIFECYCLE",
		DeletionPolicyVersion: "TRADING_DELETION_V1",
		VersionSetJSON:        string(encoded),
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
		NextID: func(context.Context) (int64, error) { return h.ids.Add(1), nil },
		Now:    func() time.Time { return instant },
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
		func(context.Context, *string) (pinport.Selection, error) {
			h.selected.Add(1)
			return selection(t, profile("TRADING_DATA_POLICY_V1")), nil
		},
		func(context.Context) (importing.ID, error) { return importing.ID(h.ids.Add(1)), nil },
		func() time.Time { return instant },
		func(context.Context, account.OwnerID) error { return nil },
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
	if table != "trading_import_sessions" && table != "trading_idempotency" {
		t.Fatal("unexpected fixture table")
	}

	if err := h.pool.QueryRow(h.ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal(err)
	}

	return n
}
