package importcreate_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"
)

// The grant update and cancellation of the test Compute, with the conditions the Compute routes check (D13 unit
// U7).

type jobCall struct {
	jobID string
	analyticsCall
}

type grantReceipt struct {
	sent string
	body map[string]any
}

func (f *fakeAnalytics) serveJob(w http.ResponseWriter, path string, call analyticsCall) bool {
	rest, ok := strings.CutPrefix(path, statusPath)
	if !ok {
		return false
	}
	jobID, operation, ok := strings.Cut(rest, "/")
	if !ok || call.credential != computeCredential || len(call.raw) != 0 && json.Unmarshal(call.raw, &call.body) != nil {
		w.WriteHeader(http.StatusNotImplemented)
		return true
	}
	asked := jobCall{jobID: jobID, analyticsCall: call}

	f.mu.Lock()
	var replaced func(http.ResponseWriter, jobCall) bool
	switch operation {
	case "input-grants":
		f.updates, replaced = append(f.updates, asked), f.renew
	case "cancellation":
		f.cancels, replaced = append(f.cancels, asked), f.stop
	}
	f.mu.Unlock()
	if replaced != nil && replaced(w, asked) {
		return true
	}

	switch operation {
	case "input-grants":
		status, body := f.apply(asked)
		answer(w, status, body)
	case "cancellation":
		status, body := f.cancel(asked)
		answer(w, status, body)
	default:
		w.WriteHeader(http.StatusNotImplemented)
	}

	return true
}

func (f *fakeAnalytics) storedJob(jobID string) map[string]any {
	for _, job := range f.jobs {
		if job["jobId"] == jobID {
			return job
		}
	}

	return nil
}

func computeError(code string) map[string]any {
	return map[string]any{"code": code, "message": code, "retryable": false}
}

// apply is what Compute does with a grant update.
func (f *fakeAnalytics) apply(update jobCall) (int, map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if first, ok := f.receipts[update.key]; ok {
		if first.sent != string(update.raw) {
			return http.StatusConflict, computeError("IDEMPOTENCY_CONFLICT")
		}
		return http.StatusOK, first.body
	}
	job := f.storedJob(update.jobID)
	if job == nil {
		return http.StatusNotFound, computeError("JOB_NOT_FOUND")
	}
	if run, _ := job["coreAnalysisRunId"].(string); f.tombstones[run] {
		return http.StatusConflict, computeError("RUN_DELETED")
	}

	body := update.body
	versionSet, _ := job["targetVersionSet"].(map[string]any)
	cutoff, err := time.Parse(time.RFC3339Nano, job["retryCutoffAt"].(string))
	expected, parseErr := time.Parse(time.RFC3339Nano, body["expectedRetryCutoffAt"].(string))
	if job["status"] != "PENDING" || !sameNumber(job["grantRevision"], body["expectedGrantRevision"]) ||
		job["attemptToken"] != body["expectedAttemptToken"] || job["expectedInputHash"] != body["expectedInputHash"] ||
		versionSet["versionSetHash"] != body["versionSetHash"] ||
		!sameNumber(job["deletionGeneration"], body["deletionGeneration"]) ||
		err != nil || parseErr != nil || !cutoff.Equal(expected) {
		return http.StatusConflict, computeError("STALE_GRANT_UPDATE")
	}

	for _, role := range []string{ledgerFile, manifestFile} {
		sent, _ := body[role].(map[string]any)
		for _, create := range f.calls {
			if create.body["coreAnalysisRunId"] != job["coreAnalysisRunId"] {
				continue
			}
			first := create.body[role].(map[string]any)
			for _, name := range []string{"coreReferenceId", "mediaType", "byteSize", "sha256"} {
				if first[name] != sent[name] {
					return http.StatusConflict, computeError("ARTIFACT_IDENTITY_CONFLICT")
				}
			}
		}
		expires, err := time.Parse(time.RFC3339Nano, sent["expiresAt"].(string))
		if err != nil || !expires.After(time.Now()) || expires.After(time.Now().Add(5*time.Minute)) {
			return http.StatusConflict, computeError("INPUT_REFERENCE_EXPIRED")
		}
	}

	attempt, next := job["attempt"].(int), body["nextAttemptToken"]
	retry, _ := job["retryAvailable"].(bool)
	_, failed := job["lastAttemptFailure"]
	switch body["mode"] {
	case "REPLACE_QUEUED_GRANTS":
		if retry || failed || next != job["attemptToken"] {
			return http.StatusConflict, computeError("STALE_GRANT_UPDATE")
		}
	case "START_RETRY_ATTEMPT":
		if !retry || !failed || next == job["attemptToken"] || attempt >= 3 {
			return http.StatusConflict, computeError("STALE_GRANT_UPDATE")
		}
		attempt++
	default:
		return http.StatusBadRequest, computeError("REQUEST_INVALID")
	}

	revision := number(job["grantRevision"]) + 1
	job["grantRevision"], job["attempt"], job["attemptToken"], job["retryAvailable"] = revision, attempt, next, false
	delete(job, "lastAttemptFailure")
	receipt := map[string]any{
		"jobId": update.jobID, "mode": body["mode"], "grantRevision": revision, "attemptToken": next,
		"attempt": attempt, "status": "PENDING", "updatedAt": time.Now().UTC().Format(time.RFC3339Nano),
	}
	if f.receipts == nil {
		f.receipts = map[string]grantReceipt{}
	}
	f.receipts[update.key] = grantReceipt{sent: string(update.raw), body: receipt}

	return http.StatusOK, receipt
}

// cancel is what Compute does with a cancellation: it stops a job that has not ended.
func (f *fakeAnalytics) cancel(asked jobCall) (int, map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()

	job := f.storedJob(asked.jobID)
	if job == nil {
		return http.StatusNotFound, computeError("JOB_NOT_FOUND")
	}
	if job["status"] == "PENDING" || job["status"] == "RUNNING" {
		job["status"], job["retryAvailable"] = "CANCELLED", false
	}

	return http.StatusAccepted, maps(job)
}

func number(value any) int {
	if stored, ok := value.(float64); ok {
		return int(stored)
	}
	stored, _ := value.(int)

	return stored
}

func sameNumber(a, b any) bool { return number(a) == number(b) }

// change edits the stored job of a Run, as a worker of Compute would.
func (f *fakeAnalytics) change(jobID string, change func(map[string]any)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f.storedJob(jobID))
}

func (f *fakeAnalytics) updated() []jobCall {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.updates)
}

func (f *fakeAnalytics) cancelled() []jobCall {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.cancels)
}

func (f *fakeAnalytics) renewWith(renew func(http.ResponseWriter, jobCall) bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.renew = renew
}

func (f *fakeAnalytics) stopWith(stop func(http.ResponseWriter, jobCall) bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stop = stop
}

// attemptFails leaves the job as Compute does after a retryable failure of its attempt.
func attemptFails(job map[string]any) {
	job["status"], job["retryAvailable"] = "PENDING", true
	job["lastAttemptFailure"] = map[string]any{
		"code": "INPUT_STREAM_ABORTED", "message": "aborted", "retryable": true,
	}
}
