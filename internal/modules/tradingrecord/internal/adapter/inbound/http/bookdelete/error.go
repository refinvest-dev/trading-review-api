package bookdelete

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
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
		(errors.Is(err, context.Canceled) && !errors.Is(err, command.ErrOutcomeUnknown)) {
		return
	}
	if r.ProtoMajor == 1 && r.Body != nil && r.Body != http.NoBody {
		w.Header().Set("Connection", "close")
	}
	status, code, message := classify(err)
	body, _ := json.Marshal(errorResponse{Code: code, Message: message, TraceID: traceID, Retryable: status == 503 || status == 504})
	w.WriteHeader(status)
	w.Write(body)
}

func classify(err error) (int, string, string) {
	if errors.Is(err, command.ErrOutcomeUnknown) {
		return 503, "DELETE_BOOK_OUTCOME_UNKNOWN", "Book 삭제 접수 결과를 확인할 수 없습니다. 같은 키와 Book으로 다시 시도해 주세요."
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
		{command.ErrAuthorityDenied, 403, "MEMBER_ACCESS_DENIED"},
		{owneradmission.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE"},
		{command.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE"},
		{owneradmission.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE"},
		{command.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE"},
		{command.ErrInvalidKey, 400, "IDEMPOTENCY_KEY_INVALID"},
		{command.ErrInvalidArgument, 400, "REQUEST_INVALID"},
		{command.ErrNotFound, 404, "RESOURCE_NOT_FOUND"},
		{command.ErrConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT"},
		{command.ErrDeleted, 410, "RESOURCE_DELETED"},
	} {
		if errors.Is(err, entry.kind) {
			return entry.status, entry.code, generic
		}
	}
	return 500, "INTERNAL_ERROR", generic
}
