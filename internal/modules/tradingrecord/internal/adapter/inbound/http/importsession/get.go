package importsession

import (
	"context"
	"crypto/tls"
	"net/http"
	"strings"
	"time"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
)

const sessionPrefix = "/internal/trading-review/v1/import-sessions/"

type GetHandler struct {
	get     func(context.Context, owneradmission.Request, func() (string, error)) (query.SessionView, error)
	timeout time.Duration
}

func NewGet(get func(context.Context, owneradmission.Request, func() (string, error)) (query.SessionView, error), timeout time.Duration) *GetHandler {
	return &GetHandler{get: get, timeout: timeout}
}

func MatchesGet(r *http.Request) bool {
	_, matched := sessionSegment(r)
	return r.Method == http.MethodGet && matched
}

func (h *GetHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	id, matched := sessionSegment(r)
	if r.Method != http.MethodGet || !matched {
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
		writeError(w, r, traceID, query.ErrInvalidArgument)
		return
	}
	if r.TLS == nil || !r.TLS.HandshakeComplete || r.TLS.Version < tls.VersionTLS12 {
		writeError(w, r, traceID, owneradmission.ErrService)
		return
	}
	credentials, err := ownertransport.ReadCredentials(r.Header)
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}

	view, err := h.get(ctx, credentials, func() (string, error) {
		return readSessionID(r, id)
	})
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}
	if view.ID != id {
		writeError(w, r, traceID, query.ErrIntegrity)
		return
	}

	body, err := marshalSession(view)
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}
	if err := ctx.Err(); err != nil {
		writeError(w, r, traceID, err)
		return
	}

	w.WriteHeader(http.StatusOK)
	w.Write(body)
}

func sessionSegment(r *http.Request) (string, bool) {
	id, prefix := strings.CutPrefix(r.URL.EscapedPath(), sessionPrefix)
	return id, prefix && id != "" && !strings.Contains(id, "/")
}

func readSessionID(r *http.Request, id string) (string, error) {
	if !canonicalID(id) || r.URL.EscapedPath() != r.URL.Path ||
		r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" ||
		r.ContentLength != 0 || len(r.TransferEncoding) != 0 || len(r.Trailer) != 0 ||
		r.Body != nil && r.Body != http.NoBody {
		return "", query.ErrInvalidArgument
	}
	for name := range r.Header {
		if strings.EqualFold(name, "Content-Encoding") {
			return "", query.ErrInvalidArgument
		}
	}
	return id, nil
}
