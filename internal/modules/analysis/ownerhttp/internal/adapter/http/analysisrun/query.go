package analysisrun

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/runquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/httpinput"
)

func (h *Handler) get(
	ctx context.Context, w http.ResponseWriter, r *http.Request, request owneradmission.Request, id string,
) {
	run, err := readOne(ctx, r, request, h.options.Access.GetRun,
		func(ctx context.Context, owner int64) (contract.Run, error) {
			return h.options.Get(ctx, query.GetQuery{OwnerID: owner, RunID: id})
		})
	if err == nil && strconv.FormatInt(run.ID, 10) != id {
		err = query.ErrIntegrity
	}
	if err != nil {
		writeError(w, r, traceID(ctx), err)
		return
	}

	writeRun(ctx, w, r, http.StatusOK, run)
}

// readOne admits a request that has neither a query nor a body, and reads one resource for its owner.
func readOne[T any](
	ctx context.Context, r *http.Request, request owneradmission.Request, authorize owneradmission.Authorize,
	read func(ctx context.Context, owner int64) (T, error),
) (T, error) {
	return readAs(ctx, request, authorize, func(ctx context.Context, owner int64) (T, error) {
		if !canonicalPath(r) || !bodiless(r) || r.URL.RawQuery != "" || r.URL.ForceQuery {
			var none T
			return none, query.ErrInvalidArgument
		}

		return read(ctx, owner)
	})
}

// readAs runs read for the Member an admitted request is delegated by. A read also checks the rest of its input, so
// that a Member without access learns nothing about it.
func readAs[T any](
	ctx context.Context, request owneradmission.Request, authorize owneradmission.Authorize,
	read func(ctx context.Context, owner int64) (T, error),
) (T, error) {
	var resource T
	found := false
	err := authorize(ctx, request, func(ctx context.Context, member owneradmission.Member) error {
		owner, err := strconv.ParseInt(member.ID, 10, 64)
		if err != nil {
			return owneradmission.ErrAuthorityUnavailable
		}

		resource, err = read(ctx, owner)
		found = err == nil
		return err
	})
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err == nil && !found {
		err = query.ErrIntegrity
	}

	return resource, err
}

func (h *Handler) list(
	ctx context.Context, w http.ResponseWriter, r *http.Request, request owneradmission.Request, book string,
) {
	var page query.Page
	var input query.ListQuery
	found := false
	err := h.options.Access.ListRuns(ctx, request, func(ctx context.Context, member owneradmission.Member) error {
		var err error
		if input, err = readListQuery(r, book); err != nil {
			return err
		}
		if input.OwnerID, err = strconv.ParseInt(member.ID, 10, 64); err != nil {
			return owneradmission.ErrAuthorityUnavailable
		}

		page, err = h.options.List(ctx, input)
		found = err == nil
		return err
	})
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		writeError(w, r, traceID(ctx), err)
		return
	}
	if !found {
		writeError(w, r, traceID(ctx), query.ErrIntegrity)
		return
	}

	writePage(ctx, w, r, input, page)
}

// readListQuery checks the Book ID and the ADR-093 page input. The Book ID is a canonical number here,
// so another spelling is a malformed request.
func readListQuery(r *http.Request, book string) (query.ListQuery, error) {
	number, err := strconv.ParseInt(book, 10, 64)
	if err != nil || number <= 0 || strconv.FormatInt(number, 10) != book || !canonicalPath(r) || !bodiless(r) ||
		r.URL.ForceQuery && r.URL.RawQuery == "" {
		return query.ListQuery{}, query.ErrInvalidArgument
	}
	page, size, ok := httpinput.ListPagination(r.URL.RawQuery)
	if !ok {
		return query.ListQuery{}, query.ErrInvalidArgument
	}

	return query.ListQuery{BookID: book, Page: page, Size: size}, nil
}

// canonicalPath refuses another spelling of a path whose IDs need no escape.
func canonicalPath(r *http.Request) bool { return r.URL.EscapedPath() == r.URL.Path }

func bodiless(r *http.Request) bool {
	if r.URL.Fragment != "" || r.ContentLength != 0 || len(r.TransferEncoding) != 0 || len(r.Trailer) != 0 ||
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
