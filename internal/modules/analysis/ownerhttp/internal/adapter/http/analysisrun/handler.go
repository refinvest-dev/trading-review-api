// Package analysisrun serves the three internal ADR-102 operations.
package analysisrun

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"strings"
	"time"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/runquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/httpinput"
	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
)

// Options holds the use cases and the admission of their operations. An operation without both is not
// served. At least one is required.
type Options struct {
	Timeout time.Duration
	Access  owneradmission.AnalysisAccess
	Admit   contract.Admit
	Get     query.Get
	List    query.List
}

type Handler struct{ options Options }

func New(o Options) (*Handler, error) {
	if o.Timeout <= 0 || (o.Admit == nil && o.Get == nil && o.List == nil) ||
		o.Admit != nil && o.Access.Admit == nil ||
		o.Get != nil && o.Access.GetRun == nil ||
		o.List != nil && o.Access.ListRuns == nil {
		return nil, owneradmission.ErrConfig
	}

	return &Handler{options: o}, nil
}

const (
	revisionPrefix = "/internal/trading-review/v1/ledger-revisions/"
	analysesSuffix = "/analyses"
	runPrefix      = "/internal/trading-review/v1/analysis-runs/"
	bookPrefix     = "/internal/trading-review/v1/books/"
	runsSuffix     = "/analysis-runs"
)

// operation serves one matched request after the shared transport checks.
type operation func(context.Context, http.ResponseWriter, *http.Request, owneradmission.Request, string)

// route also identifies requests whose path value the operation will refuse.
func (h *Handler) route(r *http.Request) (operation, string) {
	path := r.URL.EscapedPath()
	switch {
	case h.options.Admit != nil && r.Method == http.MethodPost:
		if id, ok := segment(path, revisionPrefix, analysesSuffix); ok {
			return h.admit, id
		}
	case r.Method == http.MethodGet:
		if id, ok := segment(path, runPrefix, ""); ok && h.options.Get != nil {
			return h.get, id
		}
		if id, ok := segment(path, bookPrefix, runsSuffix); ok && h.options.List != nil {
			return h.list, id
		}
	}

	return nil, ""
}

func segment(path, prefix, suffix string) (string, bool) {
	tail, prefixed := strings.CutPrefix(path, prefix)
	id, suffixed := strings.CutSuffix(tail, suffix)
	return id, prefixed && suffixed && id != "" && !strings.Contains(id, "/")
}

// Matches reports whether an enabled operation serves the request.
func (h *Handler) Matches(r *http.Request) bool {
	serve, _ := h.route(r)
	return serve != nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	serve, id := h.route(r)
	if serve == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), h.options.Timeout)
	defer cancel()
	ctx, err := tracecontext.FromHeaders(ctx, r.Header)
	traceID := tracecontext.ID(ctx)
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}
	if !httpinput.WithinRequestBudget(r) {
		writeError(w, r, traceID, contract.ErrInvalidArgument)
		return
	}
	if r.TLS == nil || !r.TLS.HandshakeComplete || r.TLS.Version < tls.VersionTLS12 {
		writeError(w, r, traceID, owneradmission.ErrService)
		return
	}
	credential, delegation, err := httpinput.Credentials(r.Header)
	switch {
	case errors.Is(err, httpinput.ErrDelegationHeader):
		writeError(w, r, traceID, owneradmission.ErrDelegation)
		return
	case err != nil:
		writeError(w, r, traceID, owneradmission.ErrService)
		return
	}

	serve(ctx, w, r, owneradmission.Request{ServiceCredential: credential, Delegation: delegation}, id)
}
