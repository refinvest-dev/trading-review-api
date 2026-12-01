// Package importsession serves the explicitly composed internal ImportSession operations.
package importsession

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
)

type CreateHandler struct {
	create  func(context.Context, owneradmission.Request, func() (command.Command, error)) (query.SessionView, error)
	timeout time.Duration
}

func NewCreate(create func(context.Context, owneradmission.Request, func() (command.Command, error)) (query.SessionView, error), timeout time.Duration) *CreateHandler {
	return &CreateHandler{create: create, timeout: timeout}
}

// MatchesCreate identifies Import POST routing before the handler validates the Book ID.
func MatchesCreate(r *http.Request) bool {
	_, matches := bookSegment(r.URL.Path)
	return r.Method == http.MethodPost && matches
}

func (h *CreateHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	book, matches := bookSegment(r.URL.Path)
	if r.Method != http.MethodPost || !matches {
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

	decoded := false
	result, err := h.create(ctx, request, func() (command.Command, error) {
		input, err := readCommand(ctx, w, r, book)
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
	writeResult(ctx, w, r, traceID, book, result)
}
