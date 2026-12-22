// Package accountcreate serves the explicitly composed internal Account POST.
package accountcreate

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
)

const Path = "/internal/trading-review/v1/accounts"

type Handler struct {
	create  func(context.Context, owneradmission.Request, func() (command.Command, error)) (command.Result, error)
	timeout time.Duration
}

func New(create func(context.Context, owneradmission.Request, func() (command.Command, error)) (command.Result, error), timeout time.Duration) *Handler {
	return &Handler{create: create, timeout: timeout}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodPost || r.URL.Path != Path {
		w.WriteHeader(http.StatusNotFound)
		return
	}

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

	result, err := h.create(ctx, request, func() (command.Command, error) {
		return readCommand(ctx, w, r)
	})
	if ctx.Err() != nil && !errors.Is(err, command.ErrOutcomeUnknown) {
		err = ctx.Err()
	}
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}
	writeResult(ctx, w, r, traceID, result)
}
