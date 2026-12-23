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
	var run contract.Run
	found := false
	err := h.options.Access.GetRun(ctx, request, func(ctx context.Context, member owneradmission.Member) error {
		if !bodiless(r) || r.URL.RawQuery != "" || r.URL.ForceQuery {
			return query.ErrInvalidArgument
		}
		owner, err := strconv.ParseInt(member.ID, 10, 64)
		if err != nil {
			return owneradmission.ErrAuthorityUnavailable
		}

		run, err = h.options.Get(ctx, query.GetQuery{OwnerID: owner, RunID: id})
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
	if !found || strconv.FormatInt(run.ID, 10) != id {
		writeError(w, r, traceID(ctx), query.ErrIntegrity)
		return
	}

	writeRun(ctx, w, r, http.StatusOK, run)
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
	if err != nil || number <= 0 || strconv.FormatInt(number, 10) != book || !bodiless(r) ||
		r.URL.ForceQuery && r.URL.RawQuery == "" {
		return query.ListQuery{}, query.ErrInvalidArgument
	}
	page, size, ok := httpinput.ListPagination(r.URL.RawQuery)
	if !ok {
		return query.ListQuery{}, query.ErrInvalidArgument
	}

	return query.ListQuery{BookID: book, Page: page, Size: size}, nil
}

// bodiless also refuses another spelling of the path and a fragment.
func bodiless(r *http.Request) bool {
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
