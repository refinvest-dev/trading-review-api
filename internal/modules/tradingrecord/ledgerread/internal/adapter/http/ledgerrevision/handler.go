// Package ledgerrevision serves the explicitly composed internal LedgerRevision reads of ADR-103.
package ledgerrevision

import (
	"context"
	"crypto/tls"
	"net/http"
	"strconv"
	"strings"
	"time"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ledgerrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
)

const (
	revisionPrefix = "/internal/trading-review/v1/ledger-revisions/"
	bookPrefix     = "/internal/trading-review/v1/books/"
	listSuffix     = "/ledger-revisions"
)

// Options holds operations that already check delegation and authority. A nil operation leaves its route
// unmatched. At least one is required.
type Options struct {
	Timeout time.Duration
	Get     func(context.Context, owneradmission.Request, func() (string, error)) (query.Revision, error)
	List    func(context.Context, owneradmission.Request, func() (owneradmission.LedgerRevisionListQuery, error)) (query.Page, error)

	// The List limits are required only when List is set.
	ListMaxInFlight      int
	ListMaxResponseBytes int
}

type Handler struct {
	options Options
	slots   chan struct{}
}

func New(o Options) (*Handler, error) {
	if o.Timeout <= 0 || o.Get == nil && o.List == nil ||
		o.List != nil && (o.ListMaxInFlight < 1 || o.ListMaxInFlight > 1024 || o.ListMaxResponseBytes < 1) {
		return nil, owneradmission.ErrConfig
	}
	return &Handler{options: o, slots: make(chan struct{}, o.ListMaxInFlight)}, nil
}

// Matches reports whether an enabled operation serves the request.
func (h *Handler) Matches(r *http.Request) bool { return h.route(r) != nil }

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	serve := h.route(r)
	if serve == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), h.options.Timeout)
	defer cancel()
	ctx, err := tracecontext.FromHeaders(ctx, r.Header)
	var credentials owneradmission.Request
	if err == nil {
		credentials, err = readCredentials(r)
	}
	if err == nil {
		err = serve(ctx, w, r, credentials)
	}
	if err != nil {
		writeError(w, r, tracecontext.ID(ctx), err)
	}
}

// operation writes a successful response itself. An error it returns has written nothing.
type operation func(context.Context, http.ResponseWriter, *http.Request, owneradmission.Request) error

func (h *Handler) route(r *http.Request) operation {
	if r.Method != http.MethodGet {
		return nil
	}
	path := r.URL.EscapedPath()
	if id, ok := strings.CutPrefix(path, revisionPrefix); ok && segment(id) && h.options.Get != nil {
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, credentials owneradmission.Request) error {
			return h.get(ctx, w, r, credentials, id)
		}
	}
	tail, ok := strings.CutPrefix(path, bookPrefix)
	if book, matched := strings.CutSuffix(tail, listSuffix); ok && matched && segment(book) && h.options.List != nil {
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, credentials owneradmission.Request) error {
			return h.list(ctx, w, r, credentials, book)
		}
	}
	return nil
}

func (h *Handler) get(ctx context.Context, w http.ResponseWriter, r *http.Request, credentials owneradmission.Request, id string) error {
	revision, err := h.options.Get(ctx, credentials, func() (string, error) {
		if !query.ValidID(id) || !pathOnly(r) || r.URL.RawQuery != "" || r.URL.ForceQuery {
			return "", query.ErrInvalidArgument
		}
		return id, nil
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	if revision.ID != id {
		return query.ErrIntegrity
	}

	body, err := encodeRevision(revision)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	w.Write(body)
	return nil
}

func (h *Handler) list(ctx context.Context, w http.ResponseWriter, r *http.Request, credentials owneradmission.Request, book string) error {
	// The admission gate frees its slot when the Query returns. The list keeps one of its own until the
	// response, which can be large, has been written.
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		return query.ErrUnavailable
	}

	page, err := h.options.List(ctx, credentials, func() (owneradmission.LedgerRevisionListQuery, error) {
		number, size, ok := ownertransport.ParseListPagination(r.URL.RawQuery)
		if !ok || !canonicalID(book) || !pathOnly(r) || r.URL.ForceQuery && r.URL.RawQuery == "" {
			return owneradmission.LedgerRevisionListQuery{}, query.ErrInvalidArgument
		}
		return owneradmission.LedgerRevisionListQuery{BookID: book, Page: number, Size: size}, nil
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}

	chunks, length, err := encodePage(ctx, page, book, h.options.ListMaxResponseBytes)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}

	w.Header().Set("Content-Length", strconv.Itoa(length))
	w.WriteHeader(http.StatusOK)
	for _, chunk := range chunks {
		if ctx.Err() != nil {
			break
		}
		if _, err := w.Write(chunk); err != nil {
			break
		}
	}
	return nil
}

func readCredentials(r *http.Request) (owneradmission.Request, error) {
	if !ownertransport.WithinRequestBudget(r) {
		return owneradmission.Request{}, query.ErrInvalidArgument
	}
	if r.TLS == nil || !r.TLS.HandshakeComplete || r.TLS.Version < tls.VersionTLS12 {
		return owneradmission.Request{}, owneradmission.ErrService
	}
	return ownertransport.ReadCredentials(r.Header)
}

// pathOnly refuses an escaped path and anything that carries or announces a body.
func pathOnly(r *http.Request) bool {
	if r.URL.EscapedPath() != r.URL.Path || r.URL.Fragment != "" ||
		r.ContentLength != 0 || len(r.TransferEncoding) != 0 || len(r.Trailer) != 0 ||
		r.Body != nil && r.Body != http.NoBody {
		return false
	}
	for name := range r.Header {
		if strings.EqualFold(name, "Content-Encoding") || strings.EqualFold(name, "Trailer") {
			return false
		}
	}
	return true
}

func segment(value string) bool { return value != "" && !strings.Contains(value, "/") }

func canonicalID(value string) bool {
	id, err := strconv.ParseInt(value, 10, 64)
	return err == nil && id > 0 && strconv.FormatInt(id, 10) == value
}
