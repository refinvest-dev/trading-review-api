// Package importsession serves the explicitly composed internal ImportSession operations.
package importsession

import (
	"context"
	"net/http"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importretry"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

// Handler routes a request to one of the operations enabled by Options.
type Handler struct {
	create   *createHandler
	validate *validateHandler
	retry    *retryHandler
	get      *getHandler
	list     *listHandler
	upload   *uploadHandler
}

// Options holds operations that already check delegation and authority.
// A nil operation leaves its route unmatched. At least one is required.
type Options struct {
	Timeout  time.Duration
	Create   func(context.Context, owneradmission.Request, func() (command.Command, error)) (query.SessionView, error)
	Validate func(context.Context, owneradmission.Request, func() (importvalidate.Command, error)) (query.SessionView, error)
	Retry    func(context.Context, owneradmission.Request, func() (importretry.Command, error)) (query.SessionView, error)
	Get      func(context.Context, owneradmission.Request, func() (string, error)) (query.SessionView, error)
	List     func(context.Context, owneradmission.Request, func() (owneradmission.ImportSessionListQuery, error)) (query.Page, error)
	Upload   func(context.Context, owneradmission.Request, string, importartifact.ReadUpload) (importartifact.Result, error)

	// The List limits are required only when List is set.
	ListMaxInFlight      int
	ListMaxResponseBytes int
}

func (o Options) Empty() bool {
	return o.Create == nil && o.Validate == nil && o.Retry == nil && o.Get == nil && o.List == nil && o.Upload == nil
}

func New(o Options) (*Handler, error) {
	if o.Timeout <= 0 || o.Empty() {
		return nil, owneradmission.ErrConfig
	}

	h := &Handler{}
	if o.Create != nil {
		h.create = newCreate(o.Create, o.Timeout)
	}
	if o.Validate != nil {
		h.validate = newValidate(o.Validate, o.Timeout)
	}
	if o.Retry != nil {
		h.retry = newRetry(o.Retry, o.Timeout)
	}
	if o.Get != nil {
		h.get = newGet(o.Get, o.Timeout)
	}
	if o.List != nil {
		list, err := newList(o.List, o.Timeout, o.ListMaxInFlight, o.ListMaxResponseBytes)
		if err != nil {
			return nil, err
		}
		h.list = list
	}
	if o.Upload != nil {
		h.upload = newUpload(o.Upload, o.Timeout)
	}
	return h, nil
}

// Matches reports whether an enabled operation serves the request.
func (h *Handler) Matches(r *http.Request) bool {
	return h.route(r) != nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	operation := h.route(r)
	if operation == nil {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusNotFound)
		return
	}

	operation.ServeHTTP(w, r)
}

func (h *Handler) route(r *http.Request) http.Handler {
	switch {
	case h.create != nil && matchesCreate(r):
		return h.create
	case h.validate != nil && matchesValidate(r):
		return h.validate
	case h.retry != nil && matchesRetry(r):
		return h.retry
	case h.get != nil && matchesGet(r):
		return h.get
	case h.list != nil && matchesList(r):
		return h.list
	case h.upload != nil && matchesUpload(r):
		return h.upload
	default:
		return nil
	}
}
