package rawdelete

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

type errorResponse struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	TraceID   string `json:"traceId"`
	Retryable bool   `json:"retryable"`
}

func writeError(w http.ResponseWriter, r *http.Request, traceID string, err error) {
	if errors.Is(r.Context().Err(), context.Canceled) ||
		(errors.Is(err, context.Canceled) && !outcomeUnknown(err)) {
		return
	}
	if r.ProtoMajor == 1 && r.Body != nil && r.Body != http.NoBody {
		w.Header().Set("Connection", "close")
	}
	status, code, message, retryable := classify(err)
	body, _ := json.Marshal(errorResponse{Code: code, Message: message, TraceID: traceID, Retryable: retryable})
	w.WriteHeader(status)
	w.Write(body)
}

func outcomeUnknown(err error) bool {
	return errors.Is(err, artifactdelete.ErrOutcomeUnknown)
}

// classify applies the ADR-098 public error table. Only a rollback-proven
// concurrent change is a retryable 409.
func classify(err error) (status int, code, message string, retryable bool) {
	if outcomeUnknown(err) {
		return 503, "DELETE_SOURCE_ARTIFACT_OUTCOME_UNKNOWN",
			"원본 삭제 접수 결과를 확인할 수 없습니다. 같은 키와 원본으로 다시 시도해 주세요.", true
	}
	const generic = "요청을 처리할 수 없습니다."
	for _, entry := range []struct {
		kind   error
		status int
		code   string
	}{
		{context.DeadlineExceeded, 504, "REQUEST_DEADLINE_EXCEEDED"},
		{owneradmission.ErrService, 401, "SERVICE_AUTHENTICATION_FAILED"},
		{owneradmission.ErrDelegation, 401, "USER_DELEGATION_INVALID"},
		{owneradmission.ErrForbidden, 403, "CALLER_NOT_ALLOWED"},
		{owneradmission.ErrMemberDenied, 403, "MEMBER_ACCESS_DENIED"},
		{artifactdelete.ErrAuthorityDenied, 403, "MEMBER_ACCESS_DENIED"},
		{owneradmission.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE"},
		{artifactdelete.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE"},
		{owneradmission.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE"},
		{artifactdelete.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE"},
		{errInvalidKey, 400, "IDEMPOTENCY_KEY_INVALID"},
		{artifactdelete.ErrInvalidKey, 400, "IDEMPOTENCY_KEY_INVALID"},
		{errInvalidInput, 400, "REQUEST_INVALID"},
		{artifactdelete.ErrInvalidArgument, 400, "REQUEST_INVALID"},
		{artifactdelete.ErrNotFound, 404, "RESOURCE_NOT_FOUND"},
		{artifactdelete.ErrConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT"},
		{artifactdelete.ErrDeleted, 410, "RESOURCE_DELETED"},
	} {
		if errors.Is(err, entry.kind) {
			return entry.status, entry.code, generic, entry.status == 503 || entry.status == 504
		}
	}
	if errors.Is(err, artifactdelete.ErrConcurrent) {
		return 409, "CONCURRENT_MODIFICATION", generic, true
	}
	return 500, "INTERNAL_ERROR", generic, false
}
