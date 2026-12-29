package importsession

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importretry"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
)

const retrySuffix = "/retry"

type retryHandler struct {
	retry   func(context.Context, owneradmission.Request, func() (importretry.Command, error)) (query.SessionView, error)
	timeout time.Duration
}

func newRetry(
	retry func(context.Context, owneradmission.Request, func() (importretry.Command, error)) (query.SessionView, error),
	timeout time.Duration,
) *retryHandler {
	return &retryHandler{retry: retry, timeout: timeout}
}

// matchesRetry identifies the retry POST before the handler validates the Session ID.
func matchesRetry(r *http.Request) bool {
	_, matches := actionSegment(r, retrySuffix)
	return r.Method == http.MethodPost && matches
}

func (h *retryHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	id, matches := actionSegment(r, retrySuffix)
	if r.Method != http.MethodPost || !matches {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()
	ctx, err := tracecontext.FromHeaders(ctx, r.Header)
	traceID := tracecontext.ID(ctx)
	if err != nil {
		writeRetryError(w, r, traceID, err)
		return
	}
	if !ownertransport.WithinRequestBudget(r) {
		writeRetryError(w, r, traceID, importretry.ErrInvalidArgument)
		return
	}
	if r.TLS == nil || !r.TLS.HandshakeComplete || r.TLS.Version < tls.VersionTLS12 {
		writeRetryError(w, r, traceID, owneradmission.ErrService)
		return
	}
	credentials, err := ownertransport.ReadCredentials(r.Header)
	if err != nil {
		writeRetryError(w, r, traceID, err)
		return
	}

	decoded := false
	view, err := h.retry(ctx, credentials, func() (importretry.Command, error) {
		input, err := readRetryCommand(r, id)
		decoded = err == nil
		return input, err
	})
	if ctx.Err() != nil && !errors.Is(err, importretry.ErrOutcomeUnknown) {
		err = ctx.Err()
	}
	if err != nil {
		writeRetryError(w, r, traceID, err)
		return
	}
	if !decoded || view.ID != id {
		writeRetryError(w, r, traceID, importretry.ErrIntegrity)
		return
	}

	body, err := marshalSession(view)
	if err != nil {
		writeRetryError(w, r, traceID, err)
		return
	}
	if err := ctx.Err(); err != nil {
		writeRetryError(w, r, traceID, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
	w.Write(body)
}

// readRetryCommand accepts only the path ID and one Idempotency-Key. A retry has no query and no body.
func readRetryCommand(r *http.Request, id string) (importretry.Command, error) {
	if _, err := readSessionID(r, id); err != nil {
		return importretry.Command{}, importretry.ErrInvalidArgument
	}
	for name := range r.Header {
		if strings.EqualFold(name, "Trailer") {
			return importretry.Command{}, importretry.ErrInvalidArgument
		}
	}

	key, ok := ownertransport.SingleHeader(r.Header, "Idempotency-Key", 128)
	if !ok || !idempotency.ValidKey(key) {
		return importretry.Command{}, errKeyInvalid
	}
	session, _ := parseSessionID(id)
	return importretry.Command{SessionID: session, Key: key}, nil
}

// goneResponse is the 410 of a retry, which also tells the owner what to do (ADR-110).
type goneResponse struct {
	errorResponse
	UserAction string    `json:"userAction"`
	OccurredAt time.Time `json:"occurredAt"`
}

func writeRetryError(w http.ResponseWriter, r *http.Request, traceID string, err error) {
	message, action := "", ""
	switch {
	case errors.Is(err, importretry.ErrArtifactExpired), errors.Is(err, importretry.ErrArtifactDeleted):
		message, action = "원본을 다시 업로드해 주세요.", "REUPLOAD_REQUIRED"
	case errors.Is(err, importretry.ErrDeleted):
		message, action = "삭제된 자료입니다.", "NONE"
	default:
		writeError(w, r, traceID, err)
		return
	}

	status, code, _, retryable := classification(err)
	data, _ := json.Marshal(goneResponse{
		errorResponse: errorResponse{Code: code, Message: message, TraceID: traceID, Retryable: retryable},
		UserAction:    action, OccurredAt: time.Now().UTC(),
	})
	w.WriteHeader(status)
	w.Write(data)
}
