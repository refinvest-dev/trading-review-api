package ownerquery

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
)

const bookListPrefix = "/internal/trading-review/v1/accounts/"
const bookListSuffix = "/books"

func isBookListPath(path string) bool {
	return strings.HasPrefix(path, bookListPrefix) && strings.HasSuffix(path, bookListSuffix)
}

func bookListInput(r *http.Request) (owneradmission.BookListQuery, error) {
	invalid := query.ErrInvalidArgument
	escaped := r.URL.EscapedPath()
	if !isBookListPath(escaped) || r.URL.Fragment != "" || hasBody(r) || len(r.Trailer) != 0 {
		return owneradmission.BookListQuery{}, invalid
	}
	for name := range r.Header {
		if strings.EqualFold(name, "Content-Encoding") {
			return owneradmission.BookListQuery{}, invalid
		}
	}

	rawID := strings.TrimSuffix(strings.TrimPrefix(escaped, bookListPrefix), bookListSuffix)
	id, err := url.PathUnescape(rawID)
	if err != nil || r.URL.Path != bookListPrefix+id+bookListSuffix {
		return owneradmission.BookListQuery{}, invalid
	}
	value, err := strconv.ParseInt(id, 10, 64)
	if err != nil || value <= 0 || strconv.FormatInt(value, 10) != id {
		return owneradmission.BookListQuery{}, invalid
	}

	page, size, err := listPagination(r.URL.RawQuery)
	if err != nil {
		return owneradmission.BookListQuery{}, err
	}
	return owneradmission.BookListQuery{AccountID: id, Page: page, Size: size}, nil
}

func (h *Handler) serveBookList(
	w http.ResponseWriter,
	r *http.Request,
	ctx context.Context,
	traceID string,
	credentials owneradmission.Request,
) {
	var input owneradmission.BookListQuery
	decoded := false
	view, err := h.listBooks(ctx, credentials, func() (owneradmission.BookListQuery, error) {
		var err error
		input, err = bookListInput(r)
		decoded = err == nil
		return input, err
	})
	if err == nil && !decoded {
		err = query.ErrUnavailable
	}

	if err == nil {
		var data []byte
		data, err = encodeBookPage(ctx, view, input)
		if err == nil {
			if err = ctx.Err(); err == nil {
				w.WriteHeader(http.StatusOK)
				w.Write(data)
				return
			}
		}
	}
	if errors.Is(err, context.Canceled) {
		return
	}

	// Parent absence/deletion are resource errors, unlike the owner-wide Account list.
	writeError(w, traceID, err)
}
