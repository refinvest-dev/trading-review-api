package importsession

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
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
	status, code, message, retryable := classification(err)
	data, _ := json.Marshal(errorResponse{Code: code, Message: message, TraceID: traceID, Retryable: retryable})
	w.WriteHeader(status)
	w.Write(data)
}

func classification(err error) (int, string, string, bool) {
	if errors.Is(err, command.ErrOutcomeUnknown) {
		return 503, "CREATE_IMPORT_SESSION_OUTCOME_UNKNOWN", "ImportSession 생성 결과를 확인할 수 없습니다. 같은 키와 입력으로 다시 시도해 주세요.", true
	}
	const generic = "요청을 처리할 수 없습니다."
	for _, mapping := range []struct {
		kind      error
		status    int
		code      string
		retryable bool
	}{
		{context.DeadlineExceeded, 504, "REQUEST_DEADLINE_EXCEEDED", true},
		{owneradmission.ErrService, 401, "SERVICE_AUTHENTICATION_FAILED", false},
		{owneradmission.ErrDelegation, 401, "USER_DELEGATION_INVALID", false},
		{owneradmission.ErrForbidden, 403, "CALLER_NOT_ALLOWED", false},
		{owneradmission.ErrMemberDenied, 403, "MEMBER_ACCESS_DENIED", false},
		{command.ErrAuthorityDenied, 403, "MEMBER_ACCESS_DENIED", false},
		{owneradmission.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE", true},
		{command.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE", true},
		{owneradmission.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE", true},
		{command.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE", true},
		{errKeyInvalid, 400, "IDEMPOTENCY_KEY_INVALID", false},
		{command.ErrInvalidArgument, 400, "REQUEST_INVALID", false},
		{query.ErrInvalidArgument, 400, "REQUEST_INVALID", false},
		{command.ErrNotFound, 404, "RESOURCE_NOT_FOUND", false},
		{command.ErrConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT", false},
		{command.ErrDeleted, 410, "RESOURCE_DELETED", false},
		{command.ErrInvalidSourceTimezone, 422, "SOURCE_TIMEZONE_INVALID", false},
		{command.ErrInvalidReviewTimezone, 422, "REVIEW_TIMEZONE_INVALID", false},
		{errPositionMode, 422, "POSITION_MODE_UNSUPPORTED", false},
		{command.ErrVersionUnavailable, 422, "VERSION_UNAVAILABLE", false},
	} {
		if errors.Is(err, mapping.kind) {
			return mapping.status, mapping.code, generic, mapping.retryable
		}
	}
	return 500, "INTERNAL_ERROR", generic, false
}
