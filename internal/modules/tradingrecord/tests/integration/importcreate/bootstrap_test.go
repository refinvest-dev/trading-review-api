package importcreate_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
)

func bootstrapInputs(t *testing.T, h *harness) (config.ImportPins, bootstrap.ImportCreationOptions) {
	t.Helper()
	installation := localInstallation(t)
	path := filepath.Join(filepath.Dir(installation.ApprovalFile), "pins.env")
	content := fmt.Sprintf(`TRADING_REVIEW_IMPORT_PIN_DIRECTORY=%q
TRADING_REVIEW_IMPORT_PIN_APPROVAL_FILE=%q
TRADING_REVIEW_IMPORT_PIN_EXPECTED_RELEASE_SHA256=%q
TRADING_REVIEW_IMPORT_PIN_PREPARE_TIMEOUT=9s
`,
		installation.ArtifactDirectory, installation.ApprovalFile, installation.ReleaseSHA256)
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	settings, err := config.ReadSettings(path, func(key string) (string, bool) {
		if key == "TRADING_REVIEW_DATABASE_URL" {
			return h.pool.Config().ConnString(), true
		}
		if key == "TRADING_REVIEW_IMPORT_PIN_PREPARE_TIMEOUT" {
			return "2s", true
		}
		return "", false
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := settings.Runtime(config.API); err != nil {
		t.Fatal(err)
	}
	pins, err := settings.ImportPins()
	if err != nil {
		t.Fatal(err)
	}

	dependencies := h.options(t)
	return pins, bootstrap.ImportCreationOptions{
		ActualBuilds:       installation.ActualBuilds, // Synthetic fixture authority only.
		NextID:             dependencies.NextID,
		Now:                dependencies.Now,
		AuthorizeOwner:     dependencies.AuthorizeOwner,
		ReplayProbeTimeout: dependencies.ReplayProbeTimeout,
	}
}

func TestBootstrapPreparedCreatorOutlivesStartupAndDoesNotReopenFiles(t *testing.T) {
	h := setup(t)
	pins, options := bootstrapInputs(t, h)
	clockCalls := 0
	options.Now = func() time.Time {
		clockCalls++
		return instant
	}
	startup, cancel := context.WithTimeout(h.ctx, 10*time.Second)
	defer cancel()
	before := h.ids.Load()
	create, err := bootstrap.PrepareImportCreator(startup, h.pool, h.runner, pins, options)
	if err != nil {
		t.Fatal(err)
	}
	if h.ids.Load() != before || h.authorized.Load() != 0 || h.selected.Load() != 0 || clockCalls != 0 {
		t.Fatal("preparation executed a request dependency")
	}
	nativeCounts(t, h, 0, 0)

	// Cancel the parent and move both file roots. On Windows this also verifies
	// that preparation released its directory handles before returning.
	cancel()
	if err := os.Rename(pins.ApprovalFile, pins.ApprovalFile+".moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(pins.ArtifactDirectory, pins.ArtifactDirectory+"-moved"); err != nil {
		t.Fatal(err)
	}

	original, err := create(h.ctx, request())
	if err != nil {
		t.Fatal("request retained preparation context or files", err)
	}
	if replay, err := create(h.ctx, request()); err != nil || replay != original || h.ids.Load() != before+1 {
		t.Fatal("original receipt needed files or another ID", err)
	}
	nativeCounts(t, h, 1, 3)

	next := request()
	next.Key = "bootstrap-request-2"
	if result, err := create(h.ctx, next); err != nil || result.SessionID == original.SessionID {
		t.Fatal("new request could not use immutable prepared snapshot", err)
	}
	nativeCounts(t, h, 2, 3)

	authorized := h.authorized.Load()
	if _, err := h.other.Exec(h.ctx, `UPDATE trading_books SET status='DELETION_PENDING',deletion_generation=1 WHERE id=9223372036854775807`); err != nil {
		t.Fatal(err)
	}
	if result, err := create(h.ctx, request()); err != command.ErrDeleted || result != (command.Result{}) || h.authorized.Load() <= authorized {
		t.Fatal("startup cached current authority/Guard", err)
	}
	nativeCounts(t, h, 2, 3)
}

func TestBootstrapPreparationFailureReturnsNoCapabilityAndBorrowsPool(t *testing.T) {
	for _, scenario := range []string{
		"missing-authority", "missing-id", "missing-clock", "invalid-replay-budget", "missing-pool", "missing-runner",
		"invalid-config", "missing-approval", "bad-approval", "missing-build", "different-build", "expired-parent", "child-deadline",
	} {
		t.Run(scenario, func(t *testing.T) {
			h := setup(t)
			pins, options := bootstrapInputs(t, h)
			pool, runner := h.pool, h.runner
			startup, cancel := context.WithTimeout(h.ctx, 10*time.Second)
			defer cancel()
			want := command.ErrUnavailable
			switch scenario {
			case "missing-authority":
				options.AuthorizeOwner = nil
			case "missing-id":
				options.NextID = nil
			case "missing-clock":
				options.Now = nil
			case "invalid-replay-budget":
				options.ReplayProbeTimeout = 0
			case "missing-pool":
				pool = nil
			case "missing-runner":
				runner = nil
			case "invalid-config":
				pins.ExpectedReleaseSHA256 = "private-invalid-release"
			case "missing-approval":
				pins.ApprovalFile += ".private-missing"
			case "bad-approval":
				if err := os.WriteFile(pins.ApprovalFile, []byte("private-invalid-record"), 0600); err != nil {
					t.Fatal(err)
				}
			case "missing-build":
				options.ActualBuilds.ComputeSHA256 = ""
			case "different-build":
				options.ActualBuilds.ComputeSHA256 = strings.Repeat("f", 64)
			case "expired-parent":
				expired, stop := context.WithDeadline(startup, time.Now().Add(-time.Second))
				defer stop()
				startup = expired
				want = context.DeadlineExceeded
			case "child-deadline":
				pins.PrepareTimeout = time.Nanosecond
				want = context.DeadlineExceeded
			}

			before := h.ids.Load()
			create, err := bootstrap.PrepareImportCreator(startup, pool, runner, pins, options)
			if create != nil || !errors.Is(err, want) || strings.Contains(err.Error(), "private-") || strings.Contains(err.Error(), pins.ArtifactDirectory) {
				t.Fatal("preparation exposed input or returned a partial capability", err)
			}
			if h.ids.Load() != before || h.authorized.Load() != 0 {
				t.Fatal("failed preparation executed a request dependency")
			}
			if err := h.pool.Ping(h.ctx); err != nil {
				t.Fatal("preparation closed caller-owned pool", err)
			}
			nativeCounts(t, h, 0, 0)
		})
	}
}
