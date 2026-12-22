// Package ownerquery adapts explicitly supplied metadata/list capabilities to HTTP. It mounts no runtime route.
package ownerquery

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
)

type Handler struct {
	account      func(context.Context, owneradmission.Request, func() (string, error)) (query.Account, error)
	book         func(context.Context, owneradmission.Request, func() (string, error)) (query.Book, error)
	listAccounts func(context.Context, owneradmission.Request, func() (owneradmission.AccountListQuery, error)) (query.AccountPage, error)
	listBooks    func(context.Context, owneradmission.Request, func() (owneradmission.BookListQuery, error)) (query.BookPage, error)
	timeout      time.Duration
}

type Options struct {
	Account      func(context.Context, owneradmission.Request, func() (string, error)) (query.Account, error)
	Book         func(context.Context, owneradmission.Request, func() (string, error)) (query.Book, error)
	ListAccounts func(context.Context, owneradmission.Request, func() (owneradmission.AccountListQuery, error)) (query.AccountPage, error)
	ListBooks    func(context.Context, owneradmission.Request, func() (owneradmission.BookListQuery, error)) (query.BookPage, error)
	Timeout      time.Duration
}

func New(o Options) (*Handler, error) {
	if (o.Account == nil) != (o.Book == nil) || (o.Account == nil && o.ListAccounts == nil && o.ListBooks == nil) || o.Timeout <= 0 {
		return nil, owneradmission.ErrConfig
	}
	return &Handler{account: o.Account, book: o.Book, listAccounts: o.ListAccounts, listBooks: o.ListBooks, timeout: o.Timeout}, nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if hasBody(r) && r.ProtoMajor == 1 {
		w.Header().Set("Connection", "close")
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()
	ctx, err := tracecontext.FromHeaders(ctx, r.Header)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			if !errors.Is(err, context.DeadlineExceeded) {
				err = query.ErrUnavailable
			}
			writeError(w, tracecontext.ID(ctx), err)
		}
		return
	}
	traceID := tracecontext.ID(ctx)
	if !ownertransport.WithinRequestBudget(r) {
		writeError(w, traceID, query.ErrInvalidArgument)
		return
	}
	account, id, route := resource(r.URL.Path)
	list := r.URL.Path == accountListPath && h.listAccounts != nil
	bookList := isBookListPath(r.URL.Path)
	if bookList {
		route = h.listBooks != nil
	} else if !list && (account && h.account == nil || !account && h.book == nil) {
		route = false
	}
	if r.Method != http.MethodGet || (!route && !list) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusNotFound)
		} else {
			writeError(w, traceID, query.ErrNotFound)
		}
		return
	}
	if r.TLS == nil || !r.TLS.HandshakeComplete || r.TLS.Version < tls.VersionTLS12 {
		writeError(w, traceID, owneradmission.ErrService)
		return
	}
	credentials, err := ownertransport.ReadCredentials(r.Header)
	if err != nil {
		writeError(w, traceID, err)
		return
	}
	if bookList {
		h.serveBookList(w, r, ctx, traceID, credentials)
		return
	}
	if list {
		h.serveAccountList(w, r, ctx, traceID, credentials)
		return
	}
	decode := func() (string, error) { return resourceID(r, id) }
	var body any
	if account {
		view, readErr := h.account(ctx, credentials, decode)
		err = readErr
		body = accountResponse{
			ID: view.ID, Venue: view.Venue, DisplayName: view.DisplayName, Status: view.Status,
			CreatedAt: view.CreatedAt.UTC(),
		}
	} else {
		view, readErr := h.book(ctx, credentials, decode)
		err = readErr
		body = bookResponse{
			ID: view.ID, TradingAccountID: view.AccountID, Venue: view.Venue, ProductFamily: view.ProductFamily,
			PositionMode: view.PositionMode, SettlementAsset: view.SettlementAsset,
			ReviewTimezone: view.ReviewTimezone, Status: view.Status, CreatedAt: view.CreatedAt.UTC(),
		}
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	if err != nil {
		writeError(w, traceID, err)
		return
	}
	writeResult(w, ctx, traceID, body)
}

func resource(path string) (account bool, id string, matched bool) {
	for _, prefix := range []string{"/internal/trading-review/v1/accounts/", "/internal/trading-review/v1/books/"} {
		if strings.HasPrefix(path, prefix) {
			return strings.Contains(prefix, "/accounts/"), strings.TrimPrefix(path, prefix), true
		}
	}
	return false, "", false
}
