package ownerhttp_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

func metric(id string) resultquery.Metric {
	return resultquery.Metric{
		RunID: 7, ResultHash: strings.Repeat("a", 64), CapabilitySnapshot: []string{"FEES"},
		Basis: resultquery.Basis{
			Period: json.RawMessage(`{}`), FundingTreatment: "EXCLUDED", OutcomeBasis: "NET_TRADING_PNL",
		},
		ID: id, DefinitionVersion: "1", Status: "AVAILABLE", FindingEligibility: "INELIGIBLE_SAMPLE",
		RequiredCapabilities: []string{}, ExcludedReasonCounts: map[string]int64{}, Values: json.RawMessage(`{}`),
	}
}

func review() resultquery.Review {
	return resultquery.Review{
		RunID: 7, RevisionID: "revision", ResultHash: strings.Repeat("a", 64), EvidenceHash: strings.Repeat("b", 64),
		VersionSet: json.RawMessage(`{}`), AnalysisConfig: json.RawMessage(`{}`),
		AnalysisConfigHash: strings.Repeat("c", 64), Basis: metric("").Basis, CapabilitySnapshot: []string{"FEES"},
		QualitySummary: json.RawMessage(`{}`),
		Metrics: []resultquery.Metric{metric("ENTRY_WITHIN_WINDOW_AFTER_LOSS"),
			metric("INITIAL_EXPOSURE_CHANGE_AFTER_LOSS"), metric(holdingMetric)},
		PublishedAt: time.Date(2026, 1, 2, 3, 4, 5, 600, time.FixedZone("KST", 9*3600)),
	}
}

func TestResultReadsFollowTheErrorTable(t *testing.T) {
	for _, c := range []struct {
		err       error
		status    int
		code      string
		retryable bool
	}{
		{resultquery.ErrInvalidArgument, 400, "REQUEST_INVALID", false},
		{resultquery.ErrNotFound, 404, "RESOURCE_NOT_FOUND", false},
		{resultquery.ErrDeleted, 410, "RESOURCE_DELETED", false},
		{resultquery.ErrNotReady, 409, "RESULT_NOT_AVAILABLE", true},
		{resultquery.ErrFailed, 409, "RESULT_NOT_AVAILABLE", false},
		{resultquery.ErrIntegrity, 500, "INTERNAL_ERROR", false},
		{resultquery.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE", true},
		{context.DeadlineExceeded, 504, "REQUEST_DEADLINE_EXCEEDED", true},
	} {
		o := options()
		o.GetReview = func(context.Context, resultquery.ReviewQuery) (resultquery.Review, error) {
			return resultquery.Review{}, c.err
		}
		o.GetMetric = func(context.Context, resultquery.MetricQuery) (resultquery.Metric, error) {
			return resultquery.Metric{}, c.err
		}
		mustFail(t, o, request(http.MethodGet, reviewPath), c.status, c.code, c.retryable)
		o.ListUnits = func(context.Context, resultquery.UnitsQuery) (resultquery.UnitPage, error) {
			return resultquery.UnitPage{}, c.err
		}
		o.GetUnit = func(context.Context, resultquery.UnitQuery) (resultquery.Unit, error) {
			return resultquery.Unit{}, c.err
		}
		o.ListPairs = func(context.Context, resultquery.PairsQuery) (resultquery.PairPage, error) {
			return resultquery.PairPage{}, c.err
		}
		o.GetUnitEvidence = func(context.Context, resultquery.EvidenceQuery) (resultquery.EvidencePage, error) {
			return resultquery.EvidencePage{}, c.err
		}
		for _, path := range []string{metricPath, unitsPath, unitPath, pairsPath, evidencePath} {
			mustFail(t, o, request(http.MethodGet, path), c.status, c.code, c.retryable)
		}
	}
}

// The admission of one operation neither opens another nor reaches its use case.
func TestResultReadsUseTheirOwnAdmission(t *testing.T) {
	refuse := func(context.Context, owneradmission.Request, func(context.Context, owneradmission.Member) error) error {
		return owneradmission.ErrMemberDenied
	}
	for path, admission := range map[string]func(*ownerAccess) *owneradmission.Authorize{
		reviewPath: func(a *ownerAccess) *owneradmission.Authorize { return &a.GetReview },
		metricPath: func(a *ownerAccess) *owneradmission.Authorize { return &a.GetMetric },
		unitsPath:  func(a *ownerAccess) *owneradmission.Authorize { return &a.ListUnits },
		unitPath:   func(a *ownerAccess) *owneradmission.Authorize { return &a.GetUnit },
		pairsPath:  func(a *ownerAccess) *owneradmission.Authorize { return &a.ListPairs },

		evidencePath: func(a *ownerAccess) *owneradmission.Authorize { return &a.GetUnitEvidence },
	} {
		o := options()
		*admission(&o.Access) = refuse
		o.GetReview = func(context.Context, resultquery.ReviewQuery) (resultquery.Review, error) {
			t.Error("a refused request reached its use case")
			return resultquery.Review{}, nil
		}
		o.GetMetric = func(context.Context, resultquery.MetricQuery) (resultquery.Metric, error) {
			t.Error("a refused request reached its use case")
			return resultquery.Metric{}, nil
		}
		o.ListUnits = func(context.Context, resultquery.UnitsQuery) (resultquery.UnitPage, error) {
			t.Error("a refused request reached its use case")
			return resultquery.UnitPage{}, nil
		}
		o.GetUnit = func(context.Context, resultquery.UnitQuery) (resultquery.Unit, error) {
			t.Error("a refused request reached its use case")
			return resultquery.Unit{}, nil
		}
		o.ListPairs = func(context.Context, resultquery.PairsQuery) (resultquery.PairPage, error) {
			t.Error("a refused request reached its use case")
			return resultquery.PairPage{}, nil
		}
		o.GetUnitEvidence = func(context.Context, resultquery.EvidenceQuery) (resultquery.EvidencePage, error) {
			t.Error("a refused request reached its use case")
			return resultquery.EvidencePage{}, nil
		}
		// Not even a malformed query is told to a Member without access.
		if path == unitsPath || path == pairsPath || path == evidencePath {
			mustFail(t, o, request(http.MethodGet, path+"?size=0"), 403, "MEMBER_ACCESS_DENIED", false)
		}
		mustFail(t, o, request(http.MethodGet, path), 403, "MEMBER_ACCESS_DENIED", false)
	}
}

type ownerAccess = owneradmission.AnalysisAccess

func TestResultReadsPassWhatThePathNames(t *testing.T) {
	o := options()
	o.GetReview = func(_ context.Context, q resultquery.ReviewQuery) (resultquery.Review, error) {
		if q != (resultquery.ReviewQuery{OwnerID: 3, RunID: "7"}) {
			t.Error("review", q)
		}
		return review(), nil
	}
	o.GetMetric = func(_ context.Context, q resultquery.MetricQuery) (resultquery.Metric, error) {
		if q != (resultquery.MetricQuery{OwnerID: 3, RunID: "7", MetricID: holdingMetric}) {
			t.Error("metric", q)
		}
		return metric(q.MetricID), nil
	}

	status, body := serve(t, o, request(http.MethodGet, reviewPath))
	lineage, present := body["lineage"]
	findings, listed := body["findings"].([]any)
	if status != 200 || len(body) != 16 || !present || lineage != nil || !listed || len(findings) != 0 ||
		body["createdAt"] != "2026-01-01T18:04:05.0000006Z" {
		t.Fatal(status, body)
	}
	status, body = serve(t, o, request(http.MethodGet, metricPath))
	memberships, _ := body["memberships"].(map[string]any)
	if status != 200 || len(body) != 18 || memberships["items"] == nil || memberships["total"] != 0.0 {
		t.Fatal(status, body)
	}

	// Paths beside the two operations are not routes.
	for _, path := range []string{getPath + "/metrics", getPath + "/metrics/", metricPath + "/", metricPath + "/review",
		getPath + "/a/review", getPath + "/a/metrics/" + holdingMetric, reviewPath + "/", getPath + "/reviews"} {
		if status, body := serve(t, o, request(http.MethodGet, path)); status != 404 || body != nil {
			t.Fatal(path, status, body)
		}
	}
}

func TestResultsOutsideThePublicSchemaAreNotSent(t *testing.T) {
	reason := "ONGOING_EPISODE"
	metrics := map[string]func(*resultquery.Metric){
		"another Run":        func(m *resultquery.Metric) { m.RunID = 8 },
		"another Metric":     func(m *resultquery.Metric) { m.ID = "ENTRY_WITHIN_WINDOW_AFTER_LOSS" },
		"result hash":        func(m *resultquery.Metric) { m.ResultHash = "" },
		"no values":          func(m *resultquery.Metric) { m.Values = nil },
		"no status":          func(m *resultquery.Metric) { m.Status = "" },
		"negative count":     func(m *resultquery.Metric) { m.ExcludedCount = -1 },
		"no reason counts":   func(m *resultquery.Metric) { m.ExcludedReasonCounts = nil },
		"no capability list": func(m *resultquery.Metric) { m.RequiredCapabilities = nil },
		"fewer memberships":  func(m *resultquery.Metric) { m.Memberships.Total = 1 },
		"reason of an included membership": func(m *resultquery.Metric) {
			m.Memberships = resultquery.Memberships{Total: 1, Items: []resultquery.Membership{
				{ReviewUnitID: "unit", Role: "SUBJECT", ExclusionReason: &reason}}}
		},
	}
	for name, change := range metrics {
		t.Run("metric "+name, func(t *testing.T) {
			o := options()
			o.GetMetric = func(_ context.Context, q resultquery.MetricQuery) (resultquery.Metric, error) {
				stored := metric(q.MetricID)
				change(&stored)
				return stored, nil
			}
			o.GetReview = func(context.Context, resultquery.ReviewQuery) (resultquery.Review, error) {
				stored := review()
				change(&stored.Metrics[2])
				return stored, nil
			}
			mustFail(t, o, request(http.MethodGet, metricPath), 500, "INTERNAL_ERROR", false)
			mustFail(t, o, request(http.MethodGet, reviewPath), 500, "INTERNAL_ERROR", false)
		})
	}

	for name, change := range map[string]func(*resultquery.Review){
		"another Run":   func(r *resultquery.Review) { r.RunID = 8 },
		"no Revision":   func(r *resultquery.Review) { r.RevisionID = "" },
		"evidence hash": func(r *resultquery.Review) { r.EvidenceHash = strings.Repeat("B", 64) },
		"config hash":   func(r *resultquery.Review) { r.AnalysisConfigHash = "" },
		"no quality":    func(r *resultquery.Review) { r.QualitySummary = nil },
		"no capability": func(r *resultquery.Review) { r.CapabilitySnapshot = nil },
		"no time":       func(r *resultquery.Review) { r.PublishedAt = time.Time{} },
		"two Metrics":   func(r *resultquery.Review) { r.Metrics = r.Metrics[:2] },
		"Metric order":  func(r *resultquery.Review) { slices.Reverse(r.Metrics) },
	} {
		t.Run("review "+name, func(t *testing.T) {
			o := options()
			o.GetReview = func(context.Context, resultquery.ReviewQuery) (resultquery.Review, error) {
				stored := review()
				change(&stored)
				return stored, nil
			}
			mustFail(t, o, request(http.MethodGet, reviewPath), 500, "INTERNAL_ERROR", false)
		})
	}

	// A use case that answers after its caller's deadline is not served.
	o := options()
	o.GetReview = func(ctx context.Context, _ resultquery.ReviewQuery) (resultquery.Review, error) {
		<-ctx.Done()
		return review(), errors.New("too late")
	}
	o.Timeout = 10 * time.Millisecond
	mustFail(t, o, request(http.MethodGet, reviewPath), 504, "REQUEST_DEADLINE_EXCEEDED", true)
}
