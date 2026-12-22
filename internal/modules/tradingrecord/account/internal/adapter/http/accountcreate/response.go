package accountcreate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/displayname"
)

type accountResponse struct {
	ID          string    `json:"id"`
	Venue       string    `json:"venue"`
	DisplayName string    `json:"displayName"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
}

type errorResponse struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	TraceID   string `json:"traceId"`
	Retryable bool   `json:"retryable"`
}

func writeResult(ctx context.Context, w http.ResponseWriter, r *http.Request, traceID string, result command.Result) {
	id, err := strconv.ParseInt(result.ID, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != result.ID || result.Venue != "BINANCE" ||
		(result.Status != "ACTIVE" && result.Status != "ARCHIVED") || result.CreatedAt.IsZero() ||
		displayname.Validate(result.DisplayName) != nil {
		writeError(w, r, traceID, command.ErrIntegrity)
		return
	}
	dto := accountResponse{
		ID: result.ID, Venue: result.Venue, DisplayName: result.DisplayName,
		Status: result.Status, CreatedAt: result.CreatedAt.UTC(),
	}
	data, err := json.Marshal(dto)
	if err != nil {
		writeError(w, r, traceID, command.ErrIntegrity)
		return
	}
	if err := ctx.Err(); err != nil {
		writeError(w, r, traceID, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	w.Write(data)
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
	const generic = "요청을 처리할 수 없습니다."
	for _, mapping := range []struct {
		kind      error
		status    int
		code      string
		retryable bool
	}{
		{command.ErrOutcomeUnknown, 503, "CREATE_ACCOUNT_OUTCOME_UNKNOWN", true},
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
		{command.ErrConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT", false},
		{command.ErrDeleted, 410, "RESOURCE_DELETED", false},
	} {
		if errors.Is(err, mapping.kind) {
			message := generic
			if mapping.kind == command.ErrOutcomeUnknown {
				message = "계정 생성 결과를 확인할 수 없습니다. 같은 키와 입력으로 다시 시도해 주세요."
			}
			return mapping.status, mapping.code, message, mapping.retryable
		}
	}
	return 500, "INTERNAL_ERROR", generic, false
}
