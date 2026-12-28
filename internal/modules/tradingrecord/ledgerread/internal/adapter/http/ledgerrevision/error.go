package ledgerrevision

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ledgerrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

type errorResponse struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	TraceID   string `json:"traceId"`
	Retryable bool   `json:"retryable"`
}

func writeError(w http.ResponseWriter, r *http.Request, traceID string, err error) {
	if errors.Is(r.Context().Err(), context.Canceled) || errors.Is(err, context.Canceled) {
		return
	}
	if r.ProtoMajor == 1 && r.Body != nil && r.Body != http.NoBody {
		w.Header().Set("Connection", "close")
	}

	status, code := classification(err)
	data, _ := json.Marshal(errorResponse{
		Code: code, Message: "요청을 처리할 수 없습니다.", TraceID: traceID, Retryable: status >= http.StatusServiceUnavailable,
	})
	w.WriteHeader(status)
	w.Write(data)
}

func classification(err error) (int, string) {
	for _, mapping := range []struct {
		kind   error
		status int
		code   string
	}{
		{context.DeadlineExceeded, 504, "REQUEST_DEADLINE_EXCEEDED"},
		{owneradmission.ErrService, 401, "SERVICE_AUTHENTICATION_FAILED"},
		{owneradmission.ErrDelegation, 401, "USER_DELEGATION_INVALID"},
		{owneradmission.ErrForbidden, 403, "CALLER_NOT_ALLOWED"},
		{owneradmission.ErrMemberDenied, 403, "MEMBER_ACCESS_DENIED"},
		{owneradmission.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE"},
		{owneradmission.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE"},
		{query.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE"},
		{query.ErrInvalidArgument, 400, "REQUEST_INVALID"},
		{query.ErrNotFound, 404, "RESOURCE_NOT_FOUND"},
		{query.ErrDeleted, 410, "RESOURCE_DELETED"},
	} {
		if errors.Is(err, mapping.kind) {
			return mapping.status, mapping.code
		}
	}
	return 500, "INTERNAL_ERROR"
}
