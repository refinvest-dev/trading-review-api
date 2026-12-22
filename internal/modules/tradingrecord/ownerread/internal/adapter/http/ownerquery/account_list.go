package ownerquery

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
)

const accountListPath = "/internal/trading-review/v1/accounts"

func accountListInput(r *http.Request) (owneradmission.AccountListQuery, error) {
	invalid := query.ErrInvalidArgument
	if r.URL.EscapedPath() != accountListPath || r.URL.Fragment != "" || hasBody(r) || len(r.Trailer) != 0 {
		return owneradmission.AccountListQuery{}, invalid
	}
	for name := range r.Header {
		if strings.EqualFold(name, "Content-Encoding") {
			return owneradmission.AccountListQuery{}, invalid
		}
	}

	page, size, err := listPagination(r.URL.RawQuery)
	if err != nil {
		return owneradmission.AccountListQuery{}, err
	}
	return owneradmission.AccountListQuery{Page: page, Size: size}, nil
}

func (h *Handler) serveAccountList(w http.ResponseWriter, r *http.Request, ctx context.Context, traceID string, credentials owneradmission.Request) {
	var input owneradmission.AccountListQuery
	decoded := false
	view, err := h.listAccounts(ctx, credentials, func() (owneradmission.AccountListQuery, error) {
		var err error
		input, err = accountListInput(r)
		decoded = err == nil
		return input, err
	})
	if err == nil && !decoded {
		err = query.ErrUnavailable
	}
	if err == nil {
		var data []byte
		data, err = encodeAccountPage(ctx, view, input)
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
	if errors.Is(err, query.ErrNotFound) || errors.Is(err, query.ErrDeleted) {
		err = query.ErrUnavailable
	}
	writeError(w, traceID, err)
}
