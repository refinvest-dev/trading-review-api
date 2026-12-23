package bookcreate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/bookstate"
)

type bookResponse struct {
	ID              string    `json:"id"`
	AccountID       string    `json:"tradingAccountId"`
	Venue           string    `json:"venue"`
	ProductFamily   string    `json:"productFamily"`
	PositionMode    string    `json:"positionMode"`
	SettlementAsset string    `json:"settlementAsset"`
	ReviewTimezone  string    `json:"reviewTimezone"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"createdAt"`
}

type errorResponse struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	TraceID   string `json:"traceId"`
	Retryable bool   `json:"retryable"`
}

func writeResult(ctx context.Context, w http.ResponseWriter, r *http.Request, traceID, parent string, result command.Result) {
	if !canonicalID(result.ID) || result.AccountID != parent || result.Venue != "BINANCE" ||
		result.ProductFamily != "LINEAR_PERPETUAL" || result.PositionMode != "ONE_WAY" || result.SettlementAsset != "USDT" ||
		result.Status != "ACTIVE" || !bookstate.ValidReviewTimezoneText(result.ReviewTimezone) || result.CreatedAt.IsZero() {
		writeError(w, r, traceID, command.ErrIntegrity)
		return
	}
	dto := bookResponse{
		ID: result.ID, AccountID: result.AccountID, Venue: result.Venue, ProductFamily: result.ProductFamily,
		PositionMode: result.PositionMode, SettlementAsset: result.SettlementAsset, ReviewTimezone: result.ReviewTimezone,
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
	if errors.Is(err, command.ErrOutcomeUnknown) {
		return 503, "CREATE_BOOK_OUTCOME_UNKNOWN", "Book 생성 결과를 확인할 수 없습니다. 같은 키와 입력으로 다시 시도해 주세요.", true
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
		{command.ErrNotFound, 404, "RESOURCE_NOT_FOUND", false},
		{command.ErrConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT", false},
		{command.ErrDeleted, 410, "RESOURCE_DELETED", false},
		{command.ErrInvalidTimezone, 422, "REVIEW_TIMEZONE_INVALID", false},
	} {
		if errors.Is(err, mapping.kind) {
			return mapping.status, mapping.code, generic, mapping.retryable
		}
	}
	return 500, "INTERNAL_ERROR", generic, false
}
