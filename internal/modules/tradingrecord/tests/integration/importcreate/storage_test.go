package importcreate_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	adapter "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func TestCreateAndReplayUseOriginalPolicyWithoutProvider(t *testing.T) {
	h := setup(t)
	create := h.creator(t, nil)
	cmd := request()
	first, err := create(h.ctx, cmd)
	if err != nil || first.SessionID == "" {
		t.Fatal("creation failed", err)
	}

	var raw, fp, policy, status string
	var created, updated time.Time
	var version, generation int64
	err = h.pool.QueryRow(h.ctx, `SELECT s.version_set_json,s.data_policy_version,s.status,s.created_at,s.updated_at,s.version,s.deletion_generation,i.payload_fingerprint
FROM trading_import_sessions s JOIN trading_idempotency i ON i.resource_id=s.id`).Scan(
		&raw,
		&policy,
		&status,
		&created,
		&updated,
		&version,
		&generation,
		&fp,
	)
	if err != nil {
		t.Fatal(err)
	}

	if raw != profile("TRADING_DATA_POLICY_V1").VersionSetJSON ||
		policy != "TRADING_DATA_POLICY_V1" ||
		status != "RECEIVED" ||
		version != 0 ||
		generation != 0 ||
		!created.Equal(instant.Truncate(time.Microsecond)) ||
		!created.Equal(updated) {
		t.Fatal("creation pin/state/time changed")
	}

	if len(fp) != 64 ||
		count(t, h, "trading_import_sessions") != 1 ||
		count(t, h, "trading_idempotency") != 1 {
		t.Fatal("atomic creation missing")
	}

	// Changed/unavailable current must not be consulted on committed replay.
	replay := h.creator(t, func(o *tradingrecord.ImportCreationOptions) {
		o.ResolvePins = func(context.Context, *string) (tradingrecord.ImportPinProfile, error) {
			t.Error("replay selected current")
			return tradingrecord.ImportPinProfile{}, command.ErrUnavailable
		}
	})

	for _, state := range []string{"RECEIVED", "VALIDATING", "ACCEPTED", "REJECTED", "PROCESSING_FAILED"} {
		t.Run(state, func(t *testing.T) {
			_, err := h.pool.Exec(h.ctx, `UPDATE trading_import_sessions SET status=$1,deletion_generation=2,version=3`, state)
			if err != nil {
				t.Fatal(err)
			}

			got, err := replay(h.ctx, cmd)
			if err != nil || got != first {
				t.Fatal("existing receipt replay failed", err)
			}
		})
	}

	v := "TRADING_DATA_POLICY_V1"
	cmd.DataPolicyVersion = &v
	if got, err := replay(h.ctx, cmd); err != nil || got != first {
		t.Fatal("explicit original policy did not replay", err)
	}

	v = "OTHER_POLICY"
	if _, err := replay(h.ctx, cmd); !errors.Is(err, command.ErrConflict) {
		t.Fatal("changed policy not conflict", err)
	}

	if h.selected.Load() != 1 ||
		h.ids.Load() != 9007199254741101 ||
		count(t, h, "trading_import_sessions") != 1 {
		t.Fatal("replay created work")
	}
}

func TestCreateReferenceAndKeyPayloadBoundaries(t *testing.T) {
	h := setup(t)
	create := h.creator(t, nil)
	cmd := request()
	first, err := create(h.ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}

	empty := ""
	cmd.ClientRequestReference = &empty
	if got, err := create(h.ctx, cmd); err != nil || got != first {
		t.Fatal("null/empty reference equivalence changed", err)
	}

	for name, ref := range map[string]string{
		"space": " ",
		"NFC":   "é",
		"NFD":   "e\u0301",
	} {
		t.Run(name, func(t *testing.T) {
			cmd.ClientRequestReference = &ref
			if _, err := create(h.ctx, cmd); !errors.Is(err, command.ErrConflict) {
				t.Fatal("changed reference not conflict", err)
			}
		})
	}

	cmd = request()
	cmd.Key = "unicode"
	ref := strings.Repeat("😀", 100)
	cmd.ClientRequestReference = &ref
	if _, err := create(h.ctx, cmd); err != nil {
		t.Fatal("100 scalars rejected", err)
	}

	ref += "😀"
	cmd.Key = "too-long"
	if _, err := create(h.ctx, cmd); !errors.Is(err, command.ErrInvalidArgument) {
		t.Fatal("101 scalars accepted", err)
	}

	ref = string([]byte{0xff})
	if _, err := create(h.ctx, cmd); !errors.Is(err, command.ErrInvalidArgument) {
		t.Fatal("invalid UTF8 accepted", err)
	}

	if count(t, h, "trading_import_sessions") != 2 {
		t.Fatal("invalid payload created rows")
	}
}

func TestCreateGuardsEveryReplayAndHidesForeignScope(t *testing.T) {
	for _, scope := range []string{
		"account archive",
		"book archive",
		"book tombstone",
		"session delete",
		"parent delete",
		"foreign",
		"missing",
	} {
		t.Run(scope, func(t *testing.T) {
			h := setup(t)
			create := h.creator(t, nil)
			cmd := request()
			_, err := create(h.ctx, cmd)
			if err != nil {
				t.Fatal(err)
			}

			want := command.ErrDeleted

			switch scope {
			case "account archive":
				_, err = h.pool.Exec(h.ctx, `UPDATE trading_accounts SET status='ARCHIVED' WHERE id=9223372036854775806`)
			case "book archive":
				_, err = h.pool.Exec(h.ctx, `UPDATE trading_books SET status='ARCHIVED' WHERE id=9223372036854775807`)
			case "book tombstone":
				_, err = h.pool.Exec(h.ctx, `INSERT INTO trading_deleted_resources VALUES($1,'TRADING_BOOK',$2,1)`, owner, bookID)
			case "session delete":
				_, err = h.pool.Exec(h.ctx, `UPDATE trading_import_sessions SET deletion_pending=true,deletion_generation=1`)
			case "parent delete":
				_, err = h.pool.Exec(h.ctx, `UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1 WHERE id=9223372036854775806`)
			case "foreign":
				cmd.BookID = "302"
				want = command.ErrNotFound
			case "missing":
				cmd.BookID = "777"
				want = command.ErrNotFound
			}

			if err != nil {
				t.Fatal(err)
			}

			if got, err := create(h.ctx, cmd); !errors.Is(err, want) || got.SessionID != "" {
				t.Fatal("guard bypass", scope, err)
			}

			if count(t, h, "trading_import_sessions") != 1 {
				t.Fatal("guard failure created rows")
			}
		})
	}
}

func TestCreateFailureRollsBackSessionAndFence(t *testing.T) {
	for _, mode := range []string{"complete", "deferred commit"} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			if mode == "deferred commit" {
				_, err := h.pool.Exec(h.ctx, `ALTER TABLE trading_import_sessions ADD CONSTRAINT session_member_fk FOREIGN KEY(id) REFERENCES members(id) DEFERRABLE INITIALLY DEFERRED`)
				if err != nil {
					t.Fatal(err)
				}
			}

			var hook func() error
			if mode == "complete" {
				hook = func() error { return command.ErrUnavailable }
			}

			s := h.application(t, hook, nil)
			got, err := s.Execute(h.ctx, request())
			if err == nil || got.SessionID != "" {
				t.Fatal("partial result escaped")
			}

			if count(t, h, "trading_import_sessions") != 0 || count(t, h, "trading_idempotency") != 0 {
				t.Fatal("partial transaction committed")
			}
		})
	}
}

func TestCreateReplyLossRecoversOriginalReceipt(t *testing.T) {
	h := setup(t)
	calls := 0
	s := h.application(t, nil, func() error {
		calls++
		if calls == 2 {
			return command.ErrOutcomeUnknown
		}

		return nil
	})
	if got, err := s.Execute(h.ctx, request()); !errors.Is(err, command.ErrOutcomeUnknown) ||
		got.SessionID != "" {
		t.Fatal("unknown result exposed", err)
	}

	if count(t, h, "trading_import_sessions") != 1 {
		t.Fatal("commit fixture did not persist")
	}

	got, err := h.creator(t, nil)(h.ctx, request())
	if err != nil || got.SessionID == "" || count(t, h, "trading_import_sessions") != 1 {
		t.Fatal("same key did not recover receipt", err)
	}
}

func TestCreateRejectsCorruptOrIncompleteMapping(t *testing.T) {
	for _, corrupt := range []string{"NULL mapping", "bad fingerprint", "bad pin", "immutable input mismatch"} {
		t.Run(corrupt, func(t *testing.T) {
			h := setup(t)
			create := h.creator(t, nil)
			_, err := create(h.ctx, request())
			if err != nil {
				t.Fatal(err)
			}

			switch corrupt {
			case "NULL mapping":
				_, err = h.pool.Exec(h.ctx, `UPDATE trading_idempotency SET resource_id=NULL`)
			case "bad fingerprint":
				_, err = h.pool.Exec(h.ctx, `UPDATE trading_idempotency SET payload_fingerprint=repeat('z',64)`)
			case "bad pin":
				_, err = h.pool.Exec(h.ctx, `UPDATE trading_import_sessions SET version_set_json='{}'`)
			case "immutable input mismatch":
				_, err = h.pool.Exec(h.ctx, `UPDATE trading_import_sessions SET review_timezone='UTC'`)
			}

			if err != nil {
				t.Fatal(err)
			}

			if _, err := create(h.ctx, request()); !errors.Is(err, command.ErrIntegrity) {
				t.Fatal("corruption not rejected safely", err)
			}

			if count(t, h, "trading_import_sessions") != 1 {
				t.Fatal("corruption caused recreation")
			}
		})
	}
}

func TestStoreRequiresLiveMatchingTxAndCommittedCreation(t *testing.T) {
	h := setup(t)
	if _, err := adapter.New(h.pool, nil).Lookup(h.ctx, account.OwnerID(owner), "key"); !errors.Is(err, command.ErrUnavailable) {
		t.Fatal("pool fallback")
	}

	var escaped *adapter.Store
	err := h.runner.Run(h.ctx, func(ctx context.Context, scope *database.Scope) error {
		escaped = adapter.New(h.pool, scope)
		if _, err := adapter.New(h.other, scope).Lookup(ctx, account.OwnerID(owner), "key"); !errors.Is(err, command.ErrUnavailable) {
			t.Fatal("foreign pool accepted")
		}

		if err := h.runner.Run(ctx, func(context.Context, *database.Scope) error { return nil }); !errors.Is(err, database.ErrNested) {
			t.Fatal("nested accepted")
		}

		if err := escaped.Complete(ctx, account.OwnerID(owner), "key", 1, strings.Repeat("a", 64)); !errors.Is(err, command.ErrIntegrity) {
			t.Fatal("completion without fence/insert accepted")
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := escaped.Lookup(h.ctx, account.OwnerID(owner), "key"); !errors.Is(err, command.ErrUnavailable) {
		t.Fatal("closed scope accepted")
	}
}

func TestCreationDependenciesAreMandatoryAndErrorsSafe(t *testing.T) {
	h := setup(t)
	m, err := tradingrecord.New(h.pool)
	if err != nil {
		t.Fatal(err)
	}

	for _, missing := range []string{"id", "clock", "authority", "pins", "probe-budget"} {
		opts := h.options(t)

		switch missing {
		case "probe-budget":
			opts.ReplayProbeTimeout = 0
		case "id":
			opts.NextID = nil
		case "clock":
			opts.Now = nil
		case "authority":
			opts.AuthorizeOwner = nil
		case "pins":
			opts.ResolvePins = nil
		}

		if fn, err := m.NewImportCreator(h.runner, opts); fn != nil || !errors.Is(err, command.ErrUnavailable) {
			t.Fatal("default dependency accepted")
		}
	}

	secret := fmt.Errorf("sensitive provider diagnostic")
	fn := h.creator(t, func(o *tradingrecord.ImportCreationOptions) {
		o.ResolvePins = func(context.Context, *string) (tradingrecord.ImportPinProfile, error) {
			return tradingrecord.ImportPinProfile{}, secret
		}
	})
	if _, err := fn(h.ctx, request()); !errors.Is(err, command.ErrUnavailable) ||
		strings.Contains(err.Error(), "sensitive") {
		t.Fatal("provider error leaked", err)
	}

	if count(t, h, "trading_import_sessions") != 0 || count(t, h, "trading_idempotency") != 0 {
		t.Fatal("provider failure admitted data")
	}
}

func TestApprovalAuthorityAndIDAllocationAreOutsideBusinessTx(t *testing.T) {
	h := setup(t)
	probe := func(ctx context.Context) {
		if err := h.runner.Run(ctx, func(ctx context.Context, s *database.Scope) error {
			var one int
			return s.Scan(ctx, h.pool, "SELECT 1", nil, &one)
		}); err != nil {
			t.Error("external capability ran inside business Tx", err)
		}
	}
	create := h.creator(t, func(o *tradingrecord.ImportCreationOptions) {
		selectPin := o.ResolvePins
		authorize := o.AuthorizeOwner
		next := o.NextID
		o.ResolvePins = func(ctx context.Context, v *string) (tradingrecord.ImportPinProfile, error) {
			probe(ctx)
			return selectPin(ctx, v)
		}
		o.AuthorizeOwner = func(ctx context.Context, v string) error {
			probe(ctx)
			return authorize(ctx, v)
		}
		o.NextID = func(ctx context.Context) (int64, error) {
			probe(ctx)
			return next(ctx)
		}
	})
	if _, err := create(h.ctx, request()); err != nil {
		t.Fatal(err)
	}
}
