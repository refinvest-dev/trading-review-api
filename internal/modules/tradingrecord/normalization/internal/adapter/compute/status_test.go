package compute

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/port"
)

var statusQuery = port.StatusQuery{JobID: "job-1", DispatchID: "dispatch", RunID: "run",
	ResultSchemaVersion: "schema", ResultHashSpecification: "hash"}

// The timestamp has the form Compute's isoformat produces.
const statusReply = `{"jobId":"job-1","coreLogicalJobId":"dispatch","coreNormalizationRunId":"run","status":"RUNNING",` +
	`"attemptToken":"token","deletionGeneration":2,"grantRevision":3,"expectedInputSetHash":"input",` +
	`"hashSpecificationVersion":"spec","targetVersionSet":{"versionSetHash":"v"},"resultSchemaVersion":"schema",` +
	`"resultHashSpecificationVersion":"hash","grantAction":"START_RETRY_ATTEMPT",` +
	`"grantRefreshDeadlineAt":"2026-12-18T10:05:00.123456+00:00","progressStage":"X"}`

func serve(t *testing.T, status int, body string, seen *http.Request) *Client {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen != nil {
			*seen = *r.Clone(t.Context())
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	return client(t, server, nil)
}

func TestStatusReadsTheJobAndChecksItsIdentity(t *testing.T) {
	var request http.Request
	got := serve(t, 200, statusReply, &request).Status(t.Context(), statusQuery)
	if got.Outcome != port.StatusFound || got.State != port.JobRunning || got.AttemptToken != "token" ||
		got.DeletionGeneration != 2 || got.GrantRevision != 3 || got.GrantAction != port.StartRetryAttempt ||
		!got.GrantDeadline.Equal(time.Date(2026, 12, 18, 10, 5, 0, 123456000, time.UTC)) ||
		string(got.TargetVersionSet) != `{"versionSetHash":"v"}` {
		t.Fatalf("%+v", got)
	}
	if request.Method != http.MethodGet || request.URL.Path != "/trading-review/normalization-jobs/job-1" ||
		request.Header.Get("X-Internal-Api-Key") != "key" || request.Header.Get("Idempotency-Key") != "" {
		t.Fatal(request.Method, request.URL.Path)
	}

	failed := strings.Replace(statusReply, `"RUNNING"`, `"FAILED","failure":{"code":"RECORD_CONFLICT","message":"m"}`, 1)
	failed = strings.Replace(failed, `,"grantAction":"START_RETRY_ATTEMPT"`, "", 1)
	got = serve(t, 200, failed, nil).Status(t.Context(), statusQuery)
	if got.State != port.JobFailed || got.FailureCode != "RECORD_CONFLICT" || got.GrantAction != port.NoGrantAction {
		t.Fatalf("%+v", got)
	}
}

func TestStatusClassifiesEveryReply(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		want   port.StatusOutcome
		code   string
	}{
		"other job":    {200, strings.Replace(statusReply, `"job-1"`, `"job-2"`, 1), port.StatusRefused, "INTERNAL_ERROR"},
		"other run":    {200, strings.Replace(statusReply, `"run"`, `"other"`, 1), port.StatusRefused, "INTERNAL_ERROR"},
		"other pin":    {200, strings.Replace(statusReply, `"schema"`, `"other"`, 1), port.StatusRefused, "RESULT_VERSION_PIN_MISMATCH"},
		"unreadable":   {200, `not json`, port.StatusUnavailable, ""},
		"oversize":     {200, `{"jobId":"` + strings.Repeat("a", maxStatusBytes) + `"}`, port.StatusUnavailable, ""},
		"unauthorized": {401, `{}`, port.StatusRefused, "INTERNAL_ERROR"},
		"invalid":      {422, `{}`, port.StatusRefused, "INTERNAL_ERROR"},
		"missing":      {404, `{}`, port.StatusUnavailable, ""},
		"incompatible": {409, `{}`, port.StatusUnavailable, ""},
		"server":       {500, `{}`, port.StatusUnavailable, ""},
	} {
		got := serve(t, tc.status, tc.body, nil).Status(t.Context(), statusQuery)
		if got.Outcome != tc.want || got.Code != tc.code {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestUpdateGrantsClassifiesEveryReply(t *testing.T) {
	update := port.GrantUpdate{JobID: "job-1", UpdateKey: "update-key", Mode: port.ReplaceQueuedGrants,
		Grants: create().Grants}
	for name, tc := range map[string]struct {
		status int
		body   string
		want   port.UpdateOutcome
	}{
		"applied":      {200, `{}`, port.UpdateAccepted},
		"conflict":     {409, `{"code":"GRANT_UPDATE_CONFLICT"}`, port.UpdateConflict},
		"stale grant":  {422, `{"code":"ARTIFACT_REFERENCE_EXPIRED"}`, port.UpdateUnknown},
		"invalid":      {422, `{}`, port.UpdateRefused},
		"unauthorized": {401, `{}`, port.UpdateRefused},
		"missing":      {404, `{}`, port.UpdateUnknown},
		"server":       {503, `{}`, port.UpdateUnknown},
	} {
		var request http.Request
		got := serve(t, tc.status, tc.body, &request).UpdateGrants(t.Context(), update)
		if got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
		if request.URL.Path != "/trading-review/normalization-jobs/job-1/grant-updates" ||
			request.Header.Get("Idempotency-Key") != "update-key" {
			t.Fatal(request.URL.Path)
		}
	}
}
