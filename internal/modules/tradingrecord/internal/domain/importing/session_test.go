package importing

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/versionset"
)

func fixture(t *testing.T) (*book.Book, NewParams, time.Time) {
	t.Helper()

	now := time.Date(2026, 11, 18, 13, 10, 0, 123456789, time.FixedZone("caller", 9*3600))
	owner := ident.OwnerID(9007199254740995)
	parentAccount, err := account.New(account.NewParams{
		ID:          9007199254740993,
		Owner:       owner,
		Venue:       "BINANCE",
		DisplayName: "계정",
	}, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	parent, err := book.New(parentAccount, book.NewParams{
		ID:              9007199254740994,
		DisplayName:     "Book",
		ProductFamily:   "LINEAR_PERPETUAL",
		PositionMode:    "ONE_WAY",
		SettlementAsset: "USDT",
		ReviewTimezone:  "UTC",
	}, now.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	params := NewParams{
		ID:                   9007199254740996,
		SourceTimezone:       "Asia/Seoul",
		ReviewTimezone:       "America/New_York",
		DeclaredPositionMode: "ONE_WAY",
		Policy: Policy{
			DataPolicyVersion:     "TRADING_DATA_POLICY_V1",
			RetentionPolicy:       "TRADING_RETENTION_V1",
			MaskingPolicyVersion:  "SOURCE_EVIDENCE_MASK_V1",
			EvidenceRetention:     "BOOK_LIFECYCLE",
			DeletionPolicyVersion: "TRADING_DELETION_V1",
		},
		Versions: versionFixture(),
	}
	return parent, params, now
}

// Synthetic structural pins. Their hashes/digests are not a registry or canonical hash oracle.
func versionFixture() versionset.Versions {
	return versionset.Versions{
		Normalizer: versionset.NormalizerVersions{
			TradeHistoryDialectVersion:    "TRADE_V1",
			PositionHistoryDialectVersion: "POSITION_V1",
			AdapterVersion:                "ADAPTER_V1",
			NormalizerVersion:             "NORMALIZER_V1",
			CanonicalSchemaVersion:        "CANONICAL_V1",
			ImplementationDigest:          "digest-normalizer-example",
			VersionSetHash:                strings.Repeat("a", 64),
		},
		Reconstruction: versionset.ReconstructionVersions{
			InstrumentTermsVersionByInstrument: map[string]string{"BTCUSDT": "TERMS_V1"},
			ReconstructionPolicyVersion:        "RECONSTRUCTION_V1",
			ReconciliationVersion:              "RECONCILIATION_V1",
			ReviewUnitSchemaVersion:            "REVIEW_UNIT_V1",
			EvidenceSchemaVersion:              "EVIDENCE_V1",
			ImplementationDigest:               "digest-reconstruction-example",
			VersionSetHash:                     strings.Repeat("b", 64),
		},
		Analytics: &versionset.AnalyticsVersions{
			MetricDefinitionVersionsByMetricID: map[string]string{
				"ENTRY_WITHIN_WINDOW_AFTER_LOSS":       "1",
				"INITIAL_EXPOSURE_CHANGE_AFTER_LOSS":   "1",
				"WIN_LOSS_HOLDING_DURATION_DIFFERENCE": "1",
			},
			FindingRuleSetVersion: "TRADING_FINDING_RULES_DISABLED_V1",
			AnalysisConfigVersion: "CONFIG_V1",
			EvidenceSchemaVersion: "EVIDENCE_V1",
			ImplementationDigest:  "digest-analytics-example",
			VersionSetHash:        strings.Repeat("c", 64),
		},
		VersionSetHash: strings.Repeat("d", 64),
	}
}

func TestNewSessionPreservesExplicitIdentityPinsAndOwnTime(t *testing.T) {
	parent, params, now := fixture(t)
	parentBefore, _ := parent.Snapshot()

	session, err := New(parent, params, now)
	if err != nil {
		t.Fatal(err)
	}

	got, err := session.Snapshot()
	if err != nil {
		t.Fatal(err)
	}

	if session.ID() != params.ID ||
		got.ID != params.ID ||
		got.BookID != parentBefore.ID ||
		got.Owner != parentBefore.Owner {
		t.Fatal("explicit large identity or inherited owner/Book changed")
	}
	if got.Status != Received || got.Version != 0 || got.DeletionGeneration != 0 || got.DeletionPending {
		t.Fatal("new Session is not a clean RECEIVED creation")
	}
	if got.SourceTimezone != params.SourceTimezone ||
		got.ReviewTimezone != params.ReviewTimezone ||
		got.DeclaredPositionMode != "ONE_WAY" {
		t.Fatal("declared input changed or inherited Book timezone")
	}
	if !reflect.DeepEqual(got.Policy, params.Policy) || !reflect.DeepEqual(got.Versions, params.Versions) {
		t.Fatal("policy/version pin changed")
	}
	if !got.CreatedAt.Equal(now) ||
		!got.UpdatedAt.Equal(now) ||
		got.CreatedAt.Location() != time.UTC ||
		got.CreatedAt.Nanosecond() != now.Nanosecond() {
		t.Fatal("metadata instant/precision changed")
	}

	parentAfter, _ := parent.Snapshot()
	if !reflect.DeepEqual(parentBefore, parentAfter) {
		t.Fatal("creation mutated parent metadata or latest pointer")
	}
}

func TestNewSessionRejectsInvalidInput(t *testing.T) {
	cases := map[string]func(*NewParams){
		"zero ID":          func(p *NewParams) { p.ID = 0 },
		"negative ID":      func(p *NewParams) { p.ID = -1 },
		"source missing":   func(p *NewParams) { p.SourceTimezone = "" },
		"source Local":     func(p *NewParams) { p.SourceTimezone = "Local" },
		"source offset":    func(p *NewParams) { p.SourceTimezone = "UTC+09:00" },
		"source injection": func(p *NewParams) { p.SourceTimezone = "UTC\nAsia/Seoul" },
		"review missing":   func(p *NewParams) { p.ReviewTimezone = "" },
		"review unknown":   func(p *NewParams) { p.ReviewTimezone = "Not/AZone" },
		"mode missing":     func(p *NewParams) { p.DeclaredPositionMode = "" },
		"hedge mode":       func(p *NewParams) { p.DeclaredPositionMode = "HEDGE" },
		"policy absent":    func(p *NewParams) { p.Policy = Policy{} },
		"versions absent":  func(p *NewParams) { p.Versions = versionset.Versions{} },
	}

	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			parent, params, now := fixture(t)
			change(&params)

			if got, err := New(parent, params, now); got != nil || !errors.Is(err, ErrInvalidInput) {
				t.Fatal("invalid creation input accepted")
			}
		})
	}
}

func TestNewSessionRejectsInvalidParent(t *testing.T) {
	parent, params, now := fixture(t)
	for name, value := range map[string]*book.Book{"nil": nil, "zero": {}} {
		t.Run(name, func(t *testing.T) {
			if got, err := New(value, params, now); got != nil || !errors.Is(err, ErrInvalidParent) {
				t.Fatal("invalid parent accepted")
			}
		})
	}

	for _, status := range []lifecycle.Status{lifecycle.Archived, lifecycle.DeletionPending, lifecycle.DeletionFailed} {
		t.Run(string(status), func(t *testing.T) {
			stored, _ := parent.Snapshot()
			stored.Status = status
			if status != lifecycle.Archived {
				stored.DeletionGeneration = 1
			}

			inactive, err := book.Restore(stored)
			if err != nil {
				t.Fatal(err)
			}

			if got, err := New(inactive, params, now); got != nil || !errors.Is(err, ErrInvalidParent) {
				t.Fatal("inactive Book accepted for creation")
			}
		})
	}
}

func TestNewSessionRequiresExplicitValidTimeWithoutParentClockOrdering(t *testing.T) {
	parent, params, now := fixture(t)
	for name, value := range map[string]time.Time{
		"zero":         {},
		"year zero":    time.Date(0, 12, 1, 0, 0, 0, 0, time.UTC),
		"year 10000":   time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC),
		"UTC overflow": time.Date(9999, 12, 31, 23, 59, 0, 0, time.FixedZone("west", -3600)),
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := New(parent, params, value); got != nil || !errors.Is(err, ErrInvalidInput) {
				t.Fatal("invalid metadata time accepted")
			}
		})
	}

	params.ID = ident.SessionID(math.MaxInt64)
	params.SourceTimezone = "Etc/UTC"
	params.ReviewTimezone = "UTC"
	beforeParent := now.Add(-24 * time.Hour)
	session, err := New(parent, params, beforeParent)
	if err != nil {
		t.Fatal("independent parent/child metadata clocks were ordered", err)
	}

	got, _ := session.Snapshot()
	if got.ID != ident.SessionID(math.MaxInt64) || got.SourceTimezone != "Etc/UTC" || !got.CreatedAt.Equal(beforeParent) {
		t.Fatal("explicit identity/timezone alias/instant changed")
	}
}

func TestCreationSnapshotRejectsZeroAndUnsupportedStoredStates(t *testing.T) {
	for name, value := range map[string]*Session{"nil": nil, "zero": {}} {
		t.Run(name, func(t *testing.T) {
			got, err := value.Snapshot()
			if !errors.Is(err, ErrInvalidState) || !reflect.DeepEqual(got, CreationSnapshot{}) {
				t.Fatal("invalid receiver exposed a partial creation snapshot")
			}
		})
	}

	cases := map[string]func(*Session){
		"ID":         func(s *Session) { s.id = 0 },
		"Book":       func(s *Session) { s.bookID = 0 },
		"owner":      func(s *Session) { s.owner = 0 },
		"mode":       func(s *Session) { s.declaredPositionMode = "HEDGE" },
		"timezone":   func(s *Session) { s.reviewTimezone = "Local" },
		"version":    func(s *Session) { s.version = 1 },
		"generation": func(s *Session) { s.deletionGeneration = 1 },
		"deleting":   func(s *Session) { s.deletionPending = true },
		"time":       func(s *Session) { s.updatedAt = s.createdAt.Add(time.Nanosecond) },
		"pin":        func(s *Session) { s.versions.Normalizer.VersionSetHash = "bad" },
	}

	for _, state := range []Status{"", "VALIDATING", "ACCEPTED", "REJECTED", "PROCESSING_FAILED", "UNKNOWN"} {
		cases["state "+string(state)] = func(s *Session) { s.status = state }
	}

	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			parent, params, now := fixture(t)
			session, err := New(parent, params, now)
			if err != nil {
				t.Fatal(err)
			}
			change(session)

			got, err := session.Snapshot()
			if !errors.Is(err, ErrInvalidState) || !reflect.DeepEqual(got, CreationSnapshot{}) {
				t.Fatal("unsupported state was exposed as a new RECEIVED session")
			}
		})
	}
}
