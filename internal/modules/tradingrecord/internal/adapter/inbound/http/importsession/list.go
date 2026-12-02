package importsession

import (
	"context"
	"crypto/tls"
	"net/http"
	"strconv"
	"strings"
	"time"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
)

type ListHandler struct {
	list     func(context.Context, owneradmission.Request, func() (owneradmission.ImportSessionListQuery, error)) (query.Page, error)
	timeout  time.Duration
	maxBytes int
	slots    chan struct{}
}

func NewList(
	list func(context.Context, owneradmission.Request, func() (owneradmission.ImportSessionListQuery, error)) (query.Page, error),
	timeout time.Duration, maxInFlight, maxBytes int,
) (*ListHandler, error) {
	if list == nil || timeout <= 0 || maxInFlight < 1 || maxInFlight > 1024 || maxBytes <= 0 {
		return nil, owneradmission.ErrConfig
	}

	return &ListHandler{list: list, timeout: timeout, maxBytes: maxBytes, slots: make(chan struct{}, maxInFlight)}, nil
}

func MatchesList(r *http.Request) bool {
	_, matches := bookSegment(r.URL.EscapedPath())
	return r.Method == http.MethodGet && matches
}

func (h *ListHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	book, matches := bookSegment(r.URL.EscapedPath())
	if r.Method != http.MethodGet || !matches {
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

	// The shared admission gate releases its slot when the Query returns.
	// List owns a slot until its potentially large response has been written.
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		writeError(w, r, traceID, query.ErrUnavailable)
		return
	}

	var input owneradmission.ImportSessionListQuery
	page, err := h.list(ctx, credentials, func() (owneradmission.ImportSessionListQuery, error) {
		request, err := readListQuery(r, book)
		input = request
		return input, err
	})
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}

	body, err := encodeSessionPage(ctx, page, input, h.maxBytes)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		writeError(w, r, traceID, err)
		return
	}

	w.Header().Set("Content-Length", strconv.Itoa(body.length))
	w.WriteHeader(http.StatusOK)
	body.write(ctx, w)
}

func readListQuery(r *http.Request, book string) (owneradmission.ImportSessionListQuery, error) {
	if !canonicalID(book) || r.URL.EscapedPath() != r.URL.Path ||
		r.URL.Fragment != "" || r.URL.ForceQuery && r.URL.RawQuery == "" ||
		r.ContentLength != 0 || len(r.TransferEncoding) != 0 || len(r.Trailer) != 0 ||
		r.Body != nil && r.Body != http.NoBody {
		return owneradmission.ImportSessionListQuery{}, query.ErrInvalidArgument
	}
	for name := range r.Header {
		if strings.EqualFold(name, "Content-Encoding") || strings.EqualFold(name, "Trailer") {
			return owneradmission.ImportSessionListQuery{}, query.ErrInvalidArgument
		}
	}

	page, size, ok := ownertransport.ParseListPagination(r.URL.RawQuery)
	if !ok {
		return owneradmission.ImportSessionListQuery{}, query.ErrInvalidArgument
	}
	return owneradmission.ImportSessionListQuery{BookID: book, Page: page, Size: size}, nil
}
