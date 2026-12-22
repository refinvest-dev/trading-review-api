// Package rawdelete serves the authenticated internal Raw-only artifact DELETE.
package rawdelete

import (
	"context"
	"crypto/tls"
	"net/http"
	"strings"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
)

const prefix = "/internal/trading-review/v1/source-artifacts/"

// Admit decodes the request after authentication and current authority.
type Admit func(context.Context, owneradmission.Request, func() (artifactdelete.Input, error)) (artifactdelete.Receipt, error)

type Handler struct {
	admit   Admit
	timeout time.Duration
}

func New(admit Admit, timeout time.Duration) (*Handler, error) {
	if admit == nil || timeout <= 0 {
		return nil, owneradmission.ErrConfig
	}
	return &Handler{admit: admit, timeout: timeout}, nil
}

// Matches selects this handler by method and exact one-segment path.
func Matches(r *http.Request) bool {
	id, matched := strings.CutPrefix(r.URL.Path, prefix)
	return r.Method == http.MethodDelete && matched && id != "" && !strings.Contains(id, "/")
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !Matches(r) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, prefix)

	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()
	ctx, err := tracecontext.FromHeaders(ctx, r.Header)
	traceID := tracecontext.ID(ctx)
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}
	if !ownertransport.WithinRequestBudget(r) {
		writeError(w, r, traceID, errInvalidInput)
		return
	}
	if r.TLS == nil || !r.TLS.HandshakeComplete || r.TLS.Version < tls.VersionTLS12 {
		writeError(w, r, traceID, owneradmission.ErrService)
		return
	}
	request, err := ownertransport.ReadCredentials(r.Header)
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}

	decoded := false
	receipt, err := h.admit(ctx, request, func() (artifactdelete.Input, error) {
		input, err := readInput(r, id)
		decoded = err == nil
		return input, err
	})
	if ctx.Err() != nil && !outcomeUnknown(err) {
		err = ctx.Err()
	}
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}
	if !decoded {
		writeError(w, r, traceID, errReceiptIntegrity)
		return
	}

	body, err := marshalReceipt(id, receipt)
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}
	if err := ctx.Err(); err != nil {
		writeError(w, r, traceID, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
	w.Write(body)
}
