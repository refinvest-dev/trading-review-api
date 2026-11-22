package importcreate_test

import (
	"context"
	"errors"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func TestPreparationFailureCleanMissReturnsOriginalErrorAndRollsBackFence(t *testing.T) {
	for _, stage := range []string{"provider", "binding", "id", "invalid-id"} {
		t.Run(stage, func(t *testing.T) {
			h := setup(t)
			providerCalls, idCalls := 0, 0
			want := command.ErrIntegrity
			create := h.creator(t, func(o *tradingrecord.ImportCreationOptions) {
				o.ResolvePins = func(context.Context, *string) (tradingrecord.ImportPinProfile, error) {
					providerCalls++
					if stage == "provider" {
						return tradingrecord.ImportPinProfile{}, command.ErrVersionUnavailable
					}
					p := profile("TRADING_DATA_POLICY_V1")
					if stage == "binding" {
						p.TermsSnapshotJSON += " "
					}
					return p, nil
				}
				o.NextID = func(context.Context) (int64, error) {
					idCalls++
					if stage == "id" {
						return 0, errors.New("private allocator diagnostic")
					}
					return 0, nil
				}
			})
			if stage == "provider" {
				want = command.ErrVersionUnavailable
			}
			if stage == "id" {
				want = command.ErrUnavailable
			}
			result, err := create(h.ctx, request())
			if err != want || result.SessionID != "" || providerCalls != 1 {
				t.Fatalf("clean miss hid preparation error or retried: %v", err)
			}
			if (stage == "provider" || stage == "binding") && idCalls != 0 {
				t.Fatal("failed selection allocated an ID")
			}
			nativeCounts(t, h, 0, 0)
			// A failed replay-only probe must not leave a key claim behind.
			if _, err := h.creator(t, nil)(h.ctx, request()); err != nil {
				t.Fatal(err)
			}
			nativeCounts(t, h, 1, 3)
		})
	}
}

func TestPreparationFailureAfterAdvisoryMissReplaysCommittedWinner(t *testing.T) {
	for _, stage := range []string{"provider", "binding", "id"} {
		t.Run(stage, func(t *testing.T) {
			h := setup(t)
			winner := h.creator(t, nil)
			var original command.Result
			commitWinner := func(ctx context.Context) {
				var err error
				original, err = winner(ctx, request())
				if err != nil {
					t.Fatal(err)
				}
			}
			providerCalls, idCalls := 0, 0
			loser := h.creator(t, func(o *tradingrecord.ImportCreationOptions) {
				o.ResolvePins = func(ctx context.Context, _ *string) (tradingrecord.ImportPinProfile, error) {
					providerCalls++
					p := profile("TRADING_DATA_POLICY_V1")
					if stage != "id" {
						commitWinner(ctx)
					}
					if stage == "provider" {
						return tradingrecord.ImportPinProfile{}, command.ErrVersionUnavailable
					}
					if stage == "binding" {
						p.ManifestJSON += " "
					}
					return p, nil
				}
				o.NextID = func(ctx context.Context) (int64, error) {
					idCalls++
					commitWinner(ctx)
					return 0, database.ErrCommitUnknown // allocator Tx, not Import Tx
				}
			})
			result, err := loser(h.ctx, request())
			if err != nil || result != original || result.SessionID == "" || providerCalls != 1 {
				t.Fatalf("preparation failure hid committed receipt: %v", err)
			}
			if stage != "id" && idCalls != 0 {
				t.Fatal("selection failure allocated ID")
			}
			nativeCounts(t, h, 1, 3)
		})
	}
}

func TestReplayOnlyProbePrefersCurrentGuardConflictAndReceiptIntegrity(t *testing.T) {
	for _, change := range []string{"guard", "conflict", "integrity"} {
		t.Run(change, func(t *testing.T) {
			h := setup(t)
			winner := h.creator(t, nil)
			loser := h.creator(t, func(o *tradingrecord.ImportCreationOptions) {
				o.ResolvePins = func(ctx context.Context, _ *string) (tradingrecord.ImportPinProfile, error) {
					if _, err := winner(ctx, request()); err != nil {
						t.Fatal(err)
					}
					var err error
					switch change {
					case "guard":
						_, err = h.pool.Exec(ctx, "UPDATE trading_books SET status='DELETION_PENDING',deletion_generation=1")
					case "integrity":
						_, err = h.pool.Exec(ctx, "UPDATE trading_import_sessions SET version_set_json='{}'")
					}
					if err != nil {
						t.Fatal(err)
					}
					return tradingrecord.ImportPinProfile{}, command.ErrVersionUnavailable
				}
			})
			cmd := request()
			if change == "conflict" {
				cmd.SourceTimezone = "UTC"
			}
			want := map[string]error{"guard": command.ErrDeleted, "conflict": command.ErrConflict, "integrity": command.ErrIntegrity}[change]
			if result, err := loser(h.ctx, cmd); err != want || result.SessionID != "" {
				t.Fatalf("preparation error masked current receipt/guard: %v", err)
			}
			nativeCounts(t, h, 1, 3)
		})
	}
}

func TestCanceledPreparationDoesNotOpenReplayProbe(t *testing.T) {
	h := setup(t)
	ctx, cancel := context.WithCancel(h.ctx)
	defer cancel()
	create := h.creator(t, func(o *tradingrecord.ImportCreationOptions) {
		o.ResolvePins = func(context.Context, *string) (tradingrecord.ImportPinProfile, error) {
			cancel()
			return tradingrecord.ImportPinProfile{}, command.ErrVersionUnavailable
		}
	})
	if result, err := create(ctx, request()); err != context.Canceled || result.SessionID != "" {
		t.Fatalf("canceled caller received preparation failure: %v", err)
	}
	nativeCounts(t, h, 0, 0)
}

func TestAuthorityUnknownIsNotImportAdmissionUnknown(t *testing.T) {
	h := setup(t)
	create := h.creator(t, func(o *tradingrecord.ImportCreationOptions) {
		o.AuthorizeOwner = func(context.Context, string) error { return database.ErrCommitUnknown }
	})
	if result, err := create(h.ctx, request()); err != command.ErrUnavailable || result.SessionID != "" {
		t.Fatalf("authority uncertainty was labeled as Import commit UNKNOWN: %v", err)
	}
	nativeCounts(t, h, 0, 0)
}
