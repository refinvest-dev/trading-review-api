package analysisrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/runquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

type errorResponse struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	TraceID   string `json:"traceId"`
	Retryable bool   `json:"retryable"`
}

const (
	genericMessage = "요청을 처리할 수 없습니다."
	inputMessage   = "이 거래 원장 버전에는 분석 입력 근거가 없습니다."
	// tradesMessage takes the count and the limit, as decimals without separators.
	tradesMessage         = "분석 기간의 거래가 %d건으로 한도 %d건을 넘습니다. 기간을 줄여 다시 요청하세요."
	outcomeUnknownMessage = "분석 접수 결과를 확인할 수 없습니다. 같은 키와 입력으로 다시 시도해 주세요."
)

func writeError(w http.ResponseWriter, r *http.Request, traceID string, err error) {
	// A caller that went away gets nothing, unless what it asked may have been committed.
	if (errors.Is(r.Context().Err(), context.Canceled) || errors.Is(err, context.Canceled)) &&
		!errors.Is(err, contract.ErrOutcomeUnknown) {
		return
	}
	if r.ProtoMajor == 1 && r.Body != nil && r.Body != http.NoBody {
		w.Header().Set("Connection", "close")
	}

	status, body := classification(err)
	body.TraceID = traceID
	data, _ := json.Marshal(body)
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// classification is the error table of ADR-102 and ADR-106 to ADR-108. Only a rolled back race, a result that is still to
// come and 503·504 can be sent again.
func classification(err error) (int, errorResponse) {
	if errors.Is(err, contract.ErrOutcomeUnknown) {
		return 503, errorResponse{Code: "RUN_TRADING_ANALYSIS_OUTCOME_UNKNOWN", Message: outcomeUnknownMessage, Retryable: true}
	}
	if errors.Is(err, contract.ErrInputUnavailable) {
		return 422, errorResponse{Code: "ANALYTICS_INPUT_UNAVAILABLE", Message: inputMessage}
	}
	var limited contract.TooManyTrades
	if errors.As(err, &limited) {
		return 422, errorResponse{
			Code: "ANALYSIS_TRADE_COUNT_EXCEEDED", Message: fmt.Sprintf(tradesMessage, limited.Count, limited.Limit),
		}
	}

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
		{contract.ErrAuthorityDenied, 403, "MEMBER_ACCESS_DENIED", false},
		{owneradmission.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE", true},
		{contract.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE", true},
		{owneradmission.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE", true},
		{contract.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE", true},
		{query.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE", true},
		{resultquery.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE", true},
		{contract.ErrInvalidKey, 400, "IDEMPOTENCY_KEY_INVALID", false},
		{contract.ErrInvalidArgument, 400, "REQUEST_INVALID", false},
		{query.ErrInvalidArgument, 400, "REQUEST_INVALID", false},
		{resultquery.ErrInvalidArgument, 400, "REQUEST_INVALID", false},
		{contract.ErrNotFound, 404, "RESOURCE_NOT_FOUND", false},
		{query.ErrNotFound, 404, "RESOURCE_NOT_FOUND", false},
		{resultquery.ErrNotFound, 404, "RESOURCE_NOT_FOUND", false},
		{contract.ErrDeleted, 410, "RESOURCE_DELETED", false},
		{query.ErrDeleted, 410, "RESOURCE_DELETED", false},
		{resultquery.ErrDeleted, 410, "RESOURCE_DELETED", false},
		{resultquery.ErrNotReady, 409, "RESULT_NOT_AVAILABLE", true},
		{resultquery.ErrFailed, 409, "RESULT_NOT_AVAILABLE", false},
		{contract.ErrPayloadConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT", false},
		{contract.ErrStateConflict, 409, "RESOURCE_STATE_CONFLICT", false},
		{contract.ErrConcurrent, 409, "CONCURRENT_MODIFICATION", true},
		{contract.ErrVersionUnavailable, 422, "VERSION_UNAVAILABLE", false},
		{contract.ErrInvalidConfig, 422, "INVALID_ANALYSIS_CONFIG", false},
	} {
		if errors.Is(err, mapping.kind) {
			return mapping.status, errorResponse{Code: mapping.code, Message: genericMessage, Retryable: mapping.retryable}
		}
	}

	return 500, errorResponse{Code: "INTERNAL_ERROR", Message: genericMessage}
}
