package subtreedelete

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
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
	status, code, message := classify(err)
	// Only a rollback-proven concurrent change is a retryable 409.
	retryable := status == 503 || status == 504 || errors.Is(err, sessiondelete.ErrConcurrent)
	body, _ := json.Marshal(errorResponse{Code: code, Message: message, TraceID: traceID, Retryable: retryable})
	w.WriteHeader(status)
	w.Write(body)
}

func outcomeUnknown(err error) bool {
	return errors.Is(err, accountdelete.ErrOutcomeUnknown) || errors.Is(err, bookdelete.ErrOutcomeUnknown) ||
		errors.Is(err, sessiondelete.ErrOutcomeUnknown)
}

func classify(err error) (int, string, string) {
	if errors.Is(err, accountdelete.ErrOutcomeUnknown) {
		return 503, "DELETE_ACCOUNT_OUTCOME_UNKNOWN", "Account 삭제 접수 결과를 확인할 수 없습니다. 같은 키와 Account로 다시 시도해 주세요."
	}
	if errors.Is(err, bookdelete.ErrOutcomeUnknown) {
		return 503, "DELETE_BOOK_OUTCOME_UNKNOWN", "Book 삭제 접수 결과를 확인할 수 없습니다. 같은 키와 Book으로 다시 시도해 주세요."
	}
	if errors.Is(err, sessiondelete.ErrOutcomeUnknown) {
		return 503, "DELETE_IMPORT_SESSION_OUTCOME_UNKNOWN", "가져오기 삭제 접수 결과를 확인할 수 없습니다. 같은 키와 가져오기로 다시 시도해 주세요."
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
		{bookdelete.ErrAuthorityDenied, 403, "MEMBER_ACCESS_DENIED"},
		{accountdelete.ErrAuthorityDenied, 403, "MEMBER_ACCESS_DENIED"},
		{sessiondelete.ErrAuthorityDenied, 403, "MEMBER_ACCESS_DENIED"},
		{owneradmission.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE"},
		{bookdelete.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE"},
		{accountdelete.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE"},
		{sessiondelete.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE"},
		{owneradmission.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE"},
		{bookdelete.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE"},
		{accountdelete.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE"},
		{sessiondelete.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE"},
		{errInvalidKey, 400, "IDEMPOTENCY_KEY_INVALID"},
		{bookdelete.ErrInvalidKey, 400, "IDEMPOTENCY_KEY_INVALID"},
		{accountdelete.ErrInvalidKey, 400, "IDEMPOTENCY_KEY_INVALID"},
		{sessiondelete.ErrInvalidKey, 400, "IDEMPOTENCY_KEY_INVALID"},
		{errInvalidInput, 400, "REQUEST_INVALID"},
		{bookdelete.ErrInvalidArgument, 400, "REQUEST_INVALID"},
		{accountdelete.ErrInvalidArgument, 400, "REQUEST_INVALID"},
		{sessiondelete.ErrInvalidArgument, 400, "REQUEST_INVALID"},
		{bookdelete.ErrNotFound, 404, "RESOURCE_NOT_FOUND"},
		{accountdelete.ErrNotFound, 404, "RESOURCE_NOT_FOUND"},
		{sessiondelete.ErrNotFound, 404, "RESOURCE_NOT_FOUND"},
		{bookdelete.ErrConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT"},
		{accountdelete.ErrConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT"},
		{sessiondelete.ErrConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT"},
		{sessiondelete.ErrConcurrent, 409, "CONCURRENT_MODIFICATION"},
		{bookdelete.ErrDeleted, 410, "RESOURCE_DELETED"},
		{accountdelete.ErrDeleted, 410, "RESOURCE_DELETED"},
		{sessiondelete.ErrDeleted, 410, "RESOURCE_DELETED"},
	} {
		if errors.Is(err, entry.kind) {
			return entry.status, entry.code, generic
		}
	}
	return 500, "INTERNAL_ERROR", generic
}
