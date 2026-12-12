// Package bookdelete serves the explicitly composed ADR-094 internal DELETE.
package bookdelete

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"strings"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
)

const bookPrefix = "/internal/trading-review/v1/books/"

type Handler struct {
	admit   owneradmission.DeleteBook
	timeout time.Duration
}

func New(admit owneradmission.DeleteBook, timeout time.Duration) (*Handler, error) {
	if admit == nil || timeout <= 0 {
		return nil, owneradmission.ErrConfig
	}
	return &Handler{admit: admit, timeout: timeout}, nil
}

func Matches(r *http.Request) bool {
	id, matched := strings.CutPrefix(r.URL.Path, bookPrefix)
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
	id := strings.TrimPrefix(r.URL.Path, bookPrefix)

	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()
	ctx, err := tracecontext.FromHeaders(ctx, r.Header)
	traceID := tracecontext.ID(ctx)
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}
	if !ownertransport.WithinRequestBudget(r) {
		writeError(w, r, traceID, command.ErrInvalidArgument)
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
	receipt, err := h.admit(ctx, request, func() (command.Input, error) {
		input, err := readInput(r, id)
		decoded = err == nil
		return input, err
	})
	if ctx.Err() != nil && !errors.Is(err, command.ErrOutcomeUnknown) {
		err = ctx.Err()
	}
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}
	if !decoded {
		writeError(w, r, traceID, command.ErrIntegrity)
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
