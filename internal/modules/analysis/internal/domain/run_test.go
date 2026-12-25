package domain

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

type keyVector struct {
	AnalyticsVersionSet struct {
		Value                  json.RawMessage `json:"value"`
		ExpectedVersionSetHash string          `json:"expectedVersionSetHash"`
	} `json:"analyticsVersionSet"`
	AnalysisLogicalKeys []struct {
		CaseID     string `json:"caseId"`
		Projection struct {
			OwnerScope              int64  `json:"ownerScope,string"`
			LedgerRevisionID        string `json:"ledgerRevisionId"`
			AnalyticsVersionSetHash string `json:"analyticsVersionSetHash"`
			AnalysisConfigHash      string `json:"analysisConfigHash"`
		} `json:"projection"`
		ExpectedSHA256 string `json:"expectedSha256"`
	} `json:"analysisLogicalKeys"`
}

// vector is the fixed copy of the context fixture of ADR-102.
func vector(t *testing.T) keyVector {
	t.Helper()
	raw, err := os.ReadFile("../../admission/testdata/analysis-admission-keys-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var out keyVector
	if err := json.Unmarshal(raw, &out); err != nil || len(out.AnalysisLogicalKeys) != 2 {
		t.Fatal("unexpected vector", err)
	}
	return out
}

func TestAdmissionHashesReproduceTheFixedVector(t *testing.T) {
	v := vector(t)
	set, err := ParseVersionSet(v.AnalyticsVersionSet.Value)
	if err != nil {
		t.Fatal(err)
	}
	computed, err := set.ComputedHash()
	if err != nil || computed != v.AnalyticsVersionSet.ExpectedVersionSetHash || computed != set.DeclaredHash() {
		t.Fatalf("analyticsVersionSetHash = %s, %v", computed, err)
	}

	for _, tc := range v.AnalysisLogicalKeys {
		p := tc.Projection
		key, err := LogicalKey(p.OwnerScope, p.LedgerRevisionID, p.AnalyticsVersionSetHash, p.AnalysisConfigHash)
		if err != nil || key != tc.ExpectedSHA256 {
			t.Errorf("%s: analysisLogicalKey = %s, %v", tc.CaseID, key, err)
		}
	}
}

func newRun(t *testing.T) Run {
	t.Helper()
	set, err := ParseVersionSet(vector(t).AnalyticsVersionSet.Value)
	if err != nil {
		t.Fatal(err)
	}
	config, err := NewConfig(ConfigParams{
		Period:                  Period{StartInclusive: "2025-01-01T00:00:00Z", EndExclusive: "2025-02-01T00:00:00Z"},
		ReviewTimezone:          "UTC",
		TimezoneDatabaseVersion: "2025a",
		MetricMinimums: MetricMinimums{ReentryEligibleLosses: 1, ExposurePairs: 2, PriorBaselineEpisodes: 3,
			HoldingWins: 2, HoldingLosses: 2},
		FindingMinimums: FindingMinimums{ReentryEligibleLosses: 5, ExposurePairs: 5, HoldingWins: 5,
			HoldingLosses: 5},
	})
	if err != nil {
		t.Fatal(err)
	}
	digest := "0000000000000000000000000000000000000000000000000000000000000000"
	run, err := NewRun(RunParams{
		ID: 1, OwnerID: 2, BookID: 3, SessionID: 4, RevisionID: "revision", LedgerContentHash: digest,
		ManifestHash: digest, QualityStatus: "ACCEPTABLE", VersionSet: set, Config: config, PublishAsLatest: true,
		PreparationTimeout: time.Hour,
	}, time.Date(2026, 12, 23, 1, 2, 3, 456789999, time.FixedZone("kst", 9*3600)))
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func TestNewRunIsQueuedWithItsDeadline(t *testing.T) {
	run := newRun(t)
	at := time.Date(2026, 12, 22, 16, 2, 3, 456789000, time.UTC)
	if run.Status != StatusPending || run.ProgressStage != StageQueued || run.CreatedAt != at || run.UpdatedAt != at ||
		run.PreparationDeadline != at.Add(time.Hour) || run.CompletedAt != nil || run.Failure != nil {
		t.Fatalf("%+v", run)
	}
}

func TestStoredRunIsRefusedWhenItNoLongerMatches(t *testing.T) {
	other := "1111111111111111111111111111111111111111111111111111111111111111"
	done := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	for name, damage := range map[string]func(*Run){
		"config":                 func(r *Run) { r.Config = []byte(`{}`) },
		"config hash":            func(r *Run) { r.ConfigHash = other },
		"version set hash":       func(r *Run) { r.VersionSetHash = other },
		"logical key":            func(r *Run) { r.LogicalKey = other },
		"revision":               func(r *Run) { r.RevisionID = "another" },
		"owner":                  func(r *Run) { r.OwnerID++ },
		"status":                 func(r *Run) { r.Status = "CANCELLED" },
		"running stage":          func(r *Run) { r.Status = StatusRunning },
		"failed without why":     func(r *Run) { r.Status, r.ProgressStage, r.CompletedAt = StatusFailed, StageTerminal, &done },
		"completed without time": func(r *Run) { r.Status, r.ProgressStage = StatusCompleted, StageTerminal },
		"quality":                func(r *Run) { r.QualityStatus = "UNKNOWN" },
	} {
		t.Run(name, func(t *testing.T) {
			run := newRun(t)
			damage(&run)
			if run.Validate() == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestWorkerTransitionsKeepTheRunValid(t *testing.T) {
	queued := newRun(t)
	later := queued.CreatedAt.Add(time.Minute)

	dispatching := queued.InputBound(later).Dispatching(later)
	if dispatching.Status != StatusPending || dispatching.ProgressStage != StageDispatching || dispatching.Version != 2 ||
		dispatching.Validate() != nil {
		t.Fatalf("dispatching %+v", dispatching)
	}
	running := dispatching.Started(later.Add(time.Second))
	if running.Status != StatusRunning || running.Version != 3 || running.CompletedAt != nil || running.Validate() != nil {
		t.Fatalf("running %+v", running)
	}

	// A clock behind the last write does not move UpdatedAt back.
	failed := dispatching.Fail(Failure{Code: "TEMPORARY_DEPENDENCY_FAILURE", Retryable: true}, queued.CreatedAt)
	if failed.Status != StatusFailed || failed.ProgressStage != StageTerminal || failed.Version != 3 ||
		failed.UpdatedAt != later || failed.CompletedAt == nil || *failed.CompletedAt != later || failed.Validate() != nil {
		t.Fatalf("failed %+v", failed)
	}
	if queued.Failure != nil || queued.Version != 0 {
		t.Fatalf("a transition changed its receiver %+v", queued)
	}
}

// The three conditions of ADR-102 for the latest analysis pointer.
func TestRunTakesTheLatestPointer(t *testing.T) {
	at := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	run := Run{ID: 5, RevisionID: "latest", PublishAsLatest: true, CreatedAt: at}
	named := func(id int64, revision string, created time.Time) *Run {
		return &Run{ID: id, RevisionID: revision, CreatedAt: created}
	}
	private := run
	private.PublishAsLatest = false
	for _, tc := range []struct {
		name    string
		run     Run
		latest  string
		current *Run
		want    bool
	}{
		{"no pointer", run, "latest", nil, true},
		{"not to be the latest", private, "latest", nil, false},
		{"older Revision", run, "newer", nil, false},
		{"Book without a Revision", run, "", nil, false},
		{"pointer to another Revision", run, "latest", named(9, "older", at.Add(time.Hour)), true},
		{"admitted later", run, "latest", named(9, "latest", at.Add(-time.Microsecond)), true},
		{"admitted earlier", run, "latest", named(1, "latest", at.Add(time.Microsecond)), false},
		{"same time, higher ID", run, "latest", named(4, "latest", at), true},
		{"same time, lower ID", run, "latest", named(6, "latest", at), false},
		{"itself", run, "latest", &run, false},
	} {
		if got := tc.run.TakesLatest(tc.latest, tc.current); got != tc.want {
			t.Errorf("%s = %v", tc.name, got)
		}
	}
}

func TestCompletedRunIsTerminal(t *testing.T) {
	at := time.Date(2026, 12, 25, 0, 0, 0, 123456789, time.UTC)
	run := Run{Status: StatusRunning, ProgressStage: StagePersistingResult, Version: 4, UpdatedAt: at.Add(time.Second)}
	done := run.Complete(at)
	// The clock does not go back behind the last transition.
	if done.validateState() != nil || done.Status != StatusCompleted || done.Version != 5 || done.Failure != nil ||
		!done.CompletedAt.Equal(run.UpdatedAt) || run.CompletedAt != nil {
		t.Fatalf("%+v", done)
	}
	if done = run.Complete(at.Add(time.Hour)); !done.CompletedAt.Equal(at.Add(time.Hour).Truncate(time.Microsecond)) {
		t.Fatal(done.CompletedAt)
	}
}
