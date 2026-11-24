package ownerquery

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
)

type accountResponse struct {
	ID          string    `json:"id"`
	Venue       string    `json:"venue"`
	DisplayName string    `json:"displayName"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
}

type bookResponse struct {
	ID               string    `json:"id"`
	TradingAccountID string    `json:"tradingAccountId"`
	Venue            string    `json:"venue"`
	ProductFamily    string    `json:"productFamily"`
	PositionMode     string    `json:"positionMode"`
	SettlementAsset  string    `json:"settlementAsset"`
	ReviewTimezone   string    `json:"reviewTimezone"`
	Status           string    `json:"status"`
	CreatedAt        time.Time `json:"createdAt"`
}

type errorResponse struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	TraceID   string `json:"traceId"`
	Retryable bool   `json:"retryable"`
}

func writeResult(w http.ResponseWriter, ctx context.Context, traceID string, value any) {
	var bounded bool
	switch view := value.(type) {
	case accountResponse:
		bounded = withinResponseBudget(view.ID, view.Venue, view.DisplayName, view.Status)
	case bookResponse:
		bounded = withinResponseBudget(view.ID, view.TradingAccountID, view.Venue, view.ProductFamily,
			view.PositionMode, view.SettlementAsset, view.ReviewTimezone, view.Status)
	}
	if !bounded {
		writeError(w, traceID, query.ErrUnavailable)
		return
	}
	data, err := json.Marshal(value)
	if err != nil || len(data) > 16<<10 {
		writeError(w, traceID, query.ErrUnavailable)
		return
	}
	if err := ctx.Err(); err != nil {
		if !errors.Is(err, context.Canceled) {
			writeError(w, traceID, err)
		}
		return
	}
	w.WriteHeader(http.StatusOK)
	w.Write(data)
}

func withinResponseBudget(values ...string) bool {
	size := 0
	for _, value := range values {
		if len(value) > (16<<10)-size || !utf8.ValidString(value) {
			return false
		}
		size += len(value)
	}
	return true
}

func writeError(w http.ResponseWriter, traceID string, err error) {
	status, code, message, retryable := classification(err)
	data, _ := json.Marshal(errorResponse{Code: code, Message: message, TraceID: traceID, Retryable: retryable})
	w.WriteHeader(status)
	w.Write(data)
}

func classification(err error) (int, string, string, bool) {
	for _, mapping := range []struct {
		kind          error
		status        int
		code, message string
		retryable     bool
	}{
		{context.DeadlineExceeded, 504, "REQUEST_DEADLINE_EXCEEDED", "Request deadline exceeded", true},
		{owneradmission.ErrService, 401, "SERVICE_AUTHENTICATION_FAILED", "Internal authentication failed", false},
		{owneradmission.ErrDelegation, 401, "USER_DELEGATION_INVALID", "Internal authentication failed", false},
		{owneradmission.ErrForbidden, 403, "CALLER_NOT_ALLOWED", "Access denied", false},
		{owneradmission.ErrMemberDenied, 403, "MEMBER_ACCESS_DENIED", "Access denied", false},
		{owneradmission.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE", "Service unavailable", true},
		{query.ErrInvalidArgument, 400, "INVALID_REQUEST", "Invalid request", false},
		{query.ErrNotFound, 404, "RESOURCE_NOT_FOUND", "Resource not found", false},
		{query.ErrDeleted, 410, "RESOURCE_DELETED", "Resource deleted", false},
	} {
		if errors.Is(err, mapping.kind) {
			return mapping.status, mapping.code, mapping.message, mapping.retryable
		}
	}
	return 503, "OWNER_QUERY_UNAVAILABLE", "Service unavailable", true
}
