package application

import (
	"strings"
	"testing"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/versionset"
)

const (
	replayHit      = "authorize begin lookup parent receipt commit"
	replayRejected = "authorize begin lookup parent receipt rollback"
)

func TestReplayReturnsTheStoredSessionWithoutPreparation(t *testing.T) {
	for _, status := range []string{"RECEIVED", "VALIDATING", "ACCEPTED", "REJECTED", "PROCESSING_FAILED"} {
		t.Run(status, func(t *testing.T) {
			r := newCreationRig(t)
			r.receipt.Status = status
			r.lookup = r.replayOf(request())
			r.want(t, request(), "21", nil, replayHit)
		})
	}

	// An omitted policy means the one stored with the Session, so both spellings are the same request.
	t.Run("explicit stored policy", func(t *testing.T) {
		r := newCreationRig(t)
		r.lookup = r.replayOf(request())
		cmd := request()
		cmd.DataPolicyVersion = text("POLICY_V1")
		r.want(t, cmd, "21", nil, replayHit)
	})
}

func TestReplayRejectsAnotherRequestWithTheSameKey(t *testing.T) {
	for name, change := range map[string]func(*command.Command){
		"source timezone": func(c *command.Command) { c.SourceTimezone = "UTC" },
		"review timezone": func(c *command.Command) { c.ReviewTimezone = "Asia/Seoul" },
		"policy":          func(c *command.Command) { c.DataPolicyVersion = text("POLICY_V2") },
		"reference":       func(c *command.Command) { c.ClientRequestReference = text("other") },
	} {
		t.Run(name, func(t *testing.T) {
			r := newCreationRig(t)
			r.lookup = r.replayOf(request())
			cmd := request()
			change(&cmd)
			r.want(t, cmd, "", command.ErrConflict, replayRejected)
		})
	}
}

func TestReplayRejectsAMalformedClaimBeforeLoadingTheReceipt(t *testing.T) {
	valid := fingerprint(request(), "POLICY_V1")
	for name, claim := range map[string]port.ImportCreationClaim{
		"no Session":            {Fingerprint: valid},
		"no fingerprint":        {SessionID: storedSession},
		"not hexadecimal":       {SessionID: storedSession, Fingerprint: strings.Repeat("g", 64)},
		"short fingerprint":     {SessionID: storedSession, Fingerprint: valid[:62]},
		"uppercase fingerprint": {SessionID: storedSession, Fingerprint: strings.ToUpper(valid)},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCreationRig(t)
			r.lookup = claim
			r.want(t, request(), "", command.ErrIntegrity, "authorize begin lookup parent rollback")
		})
	}
}

func TestReplayChecksTheStoredReceipt(t *testing.T) {
	analytics := pinnedValues(t, func(s *pinport.Selection) {
		s.Versions.Analytics = &versionset.AnalyticsVersions{
			MetricDefinitionVersionsByMetricID: map[string]string{
				"ENTRY_WITHIN_WINDOW_AFTER_LOSS":       "1",
				"INITIAL_EXPOSURE_CHANGE_AFTER_LOSS":   "1",
				"WIN_LOSS_HOLDING_DURATION_DIFFERENCE": "1",
			},
			FindingRuleSetVersion: "RULES_V1",
			AnalysisConfigVersion: "CONFIG_V1",
			EvidenceSchemaVersion: "E_V1",
			ImplementationDigest:  "digest-a",
			VersionSetHash:        hex64("f"),
		}
	})
	noTerms := pinnedValues(t, func(s *pinport.Selection) {
		s.Versions.Reconstruction.InstrumentTermsVersionByInstrument = map[string]string{}
	})

	for _, test := range []struct {
		name   string
		change func(*port.ImportCreationReceipt)
		want   error
	}{
		{"deletion pending", func(r *port.ImportCreationReceipt) { r.DeletionPending = true }, command.ErrDeleted},
		{"unknown hash rule", func(r *port.ImportCreationReceipt) { r.Origin.HashRule = "FUTURE" }, command.ErrUnavailable},
		{"no origin", func(r *port.ImportCreationReceipt) { r.Origin = pinport.NativeOrigin{} }, command.ErrIntegrity},
		{"no pins", func(r *port.ImportCreationReceipt) { r.Pins = pinport.PinnedValues{} }, command.ErrIntegrity},
		{"analytics pins", func(r *port.ImportCreationReceipt) { r.Pins = analytics }, command.ErrIntegrity},
		{"no terms", func(r *port.ImportCreationReceipt) { r.Pins = noTerms }, command.ErrIntegrity},
		{"no ID", func(r *port.ImportCreationReceipt) { r.ID = 0 }, command.ErrIntegrity},
		{"another ID", func(r *port.ImportCreationReceipt) { r.ID++ }, command.ErrIntegrity},
		{"no owner", func(r *port.ImportCreationReceipt) { r.Owner = 0 }, command.ErrIntegrity},
		{"another owner", func(r *port.ImportCreationReceipt) { r.Owner++ }, command.ErrIntegrity},
		{"no Book", func(r *port.ImportCreationReceipt) { r.BookID = 0 }, command.ErrIntegrity},
		{"another Book", func(r *port.ImportCreationReceipt) { r.BookID++ }, command.ErrIntegrity},
		{"another source timezone", func(r *port.ImportCreationReceipt) { r.SourceTimezone = "UTC" }, command.ErrIntegrity},
		{"another review timezone", func(r *port.ImportCreationReceipt) { r.ReviewTimezone = "Asia/Seoul" }, command.ErrIntegrity},
		{"invalid source timezone", func(r *port.ImportCreationReceipt) { r.SourceTimezone = "Local" }, command.ErrIntegrity},
		{"invalid review timezone", func(r *port.ImportCreationReceipt) { r.ReviewTimezone = "Local" }, command.ErrIntegrity},
		{"position mode", func(r *port.ImportCreationReceipt) { r.DeclaredPositionMode = "HEDGE" }, command.ErrIntegrity},
		{"generation", func(r *port.ImportCreationReceipt) { r.Generation = -1 }, command.ErrIntegrity},
		{"version", func(r *port.ImportCreationReceipt) { r.Version = -1 }, command.ErrIntegrity},
		{"status", func(r *port.ImportCreationReceipt) { r.Status = "received" }, command.ErrIntegrity},
		{"no creation time", func(r *port.ImportCreationReceipt) { r.CreatedAt = time.Time{} }, command.ErrIntegrity},
		{"creation after year 9999", func(r *port.ImportCreationReceipt) {
			r.CreatedAt = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
			r.UpdatedAt = r.CreatedAt
		}, command.ErrIntegrity},
		{"update after year 9999", func(r *port.ImportCreationReceipt) {
			r.UpdatedAt = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
		}, command.ErrIntegrity},
		{"update before creation", func(r *port.ImportCreationReceipt) {
			r.UpdatedAt = r.CreatedAt.Add(-time.Microsecond)
		}, command.ErrIntegrity},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := newCreationRig(t)
			r.lookup = r.replayOf(request())
			test.change(&r.receipt)
			r.want(t, request(), "", test.want, replayRejected)
		})
	}

	t.Run("load failure", func(t *testing.T) {
		r := newCreationRig(t)
		r.lookup = r.replayOf(request())
		r.fail["receipt"] = errStep
		r.want(t, request(), "", errStep, replayRejected)
	})

	// The request matches the claim, but the Session was stored with another policy.
	t.Run("another stored policy", func(t *testing.T) {
		r := newCreationRig(t)
		cmd := request()
		cmd.DataPolicyVersion = text("POLICY_V2")
		r.lookup = r.replayOf(cmd)
		r.want(t, cmd, "", command.ErrIntegrity, replayRejected)
	})
}

// A caller must not learn from a conflict that a Session is being deleted or is damaged.
func TestReplayChecksTheReceiptBeforeTheRequest(t *testing.T) {
	for name, test := range map[string]struct {
		change func(*port.ImportCreationReceipt)
		want   error
	}{
		"deletion pending": {func(r *port.ImportCreationReceipt) { r.DeletionPending = true }, command.ErrDeleted},
		"damaged":          {func(r *port.ImportCreationReceipt) { r.Status = "" }, command.ErrIntegrity},
		"another Session":  {func(r *port.ImportCreationReceipt) { r.ID++ }, command.ErrIntegrity},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCreationRig(t)
			r.lookup = r.replayOf(request())
			test.change(&r.receipt)
			cmd := request()
			cmd.ReviewTimezone = "Asia/Seoul"
			r.want(t, cmd, "", test.want, replayRejected)
		})
	}

	// The binding is compared only after the request is known to be the original one.
	t.Run("conflict before binding", func(t *testing.T) {
		r := newCreationRig(t)
		r.lookup = r.replayOf(request())
		r.receipt.BookID++
		cmd := request()
		cmd.ReviewTimezone = "Asia/Seoul"
		r.want(t, cmd, "", command.ErrConflict, replayRejected)
	})
}

func TestCreationRejectsADifferentStoredSession(t *testing.T) {
	otherPolicy := pinnedValues(t, func(s *pinport.Selection) { s.Policy.RetentionPolicy = "RETENTION_V2" })
	otherVersions := pinnedValues(t, func(s *pinport.Selection) { s.Versions.Normalizer.AdapterVersion = "ADAPTER_V2" })
	otherJSON := pinnedValues(t, func(s *pinport.Selection) { s.VersionsJSON += "\n" })

	for _, test := range []struct {
		name   string
		change func(*port.ImportCreationReceipt)
		want   error
	}{
		{"deletion pending", func(r *port.ImportCreationReceipt) { r.DeletionPending = true }, command.ErrDeleted},
		{"ID", func(r *port.ImportCreationReceipt) { r.ID++ }, command.ErrIntegrity},
		{"Book", func(r *port.ImportCreationReceipt) { r.BookID++ }, command.ErrIntegrity},
		{"owner", func(r *port.ImportCreationReceipt) { r.Owner++ }, command.ErrIntegrity},
		{"source timezone", func(r *port.ImportCreationReceipt) { r.SourceTimezone = "UTC" }, command.ErrIntegrity},
		{"review timezone", func(r *port.ImportCreationReceipt) { r.ReviewTimezone = "Asia/Seoul" }, command.ErrIntegrity},
		{"status", func(r *port.ImportCreationReceipt) { r.Status = "VALIDATING" }, command.ErrIntegrity},
		{"generation", func(r *port.ImportCreationReceipt) { r.Generation = 1 }, command.ErrIntegrity},
		{"version", func(r *port.ImportCreationReceipt) { r.Version = 1 }, command.ErrIntegrity},
		{"policy", func(r *port.ImportCreationReceipt) { r.Pins = otherPolicy }, command.ErrIntegrity},
		{"versions", func(r *port.ImportCreationReceipt) { r.Pins = otherVersions }, command.ErrIntegrity},
		{"versions JSON", func(r *port.ImportCreationReceipt) { r.Pins = otherJSON }, command.ErrIntegrity},
		{"origin", func(r *port.ImportCreationReceipt) { r.Origin.ProfileID = "profile-2" }, command.ErrIntegrity},
		{"creation time", func(r *port.ImportCreationReceipt) {
			r.CreatedAt = r.CreatedAt.Add(time.Microsecond)
			r.UpdatedAt = r.CreatedAt
		}, command.ErrIntegrity},
		{"update time", func(r *port.ImportCreationReceipt) {
			r.UpdatedAt = r.UpdatedAt.Add(time.Microsecond)
		}, command.ErrIntegrity},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := newCreationRig(t)
			r.changeInserted = test.change
			r.want(t, request(), "", test.want,
				preflightMiss, "pins id clock", "begin fence parent insert rollback")
		})
	}
}
