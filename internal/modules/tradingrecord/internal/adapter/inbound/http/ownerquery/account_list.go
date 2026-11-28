package ownerquery

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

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

	raw := r.URL.RawQuery
	if raw != "" {
		for _, part := range strings.Split(raw, "&") {
			if part == "" || !strings.Contains(part, "=") {
				return owneradmission.AccountListQuery{}, invalid
			}
		}
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return owneradmission.AccountListQuery{}, invalid
	}

	result := owneradmission.AccountListQuery{Page: 0, Size: 20}
	for key, entries := range values {
		if !utf8.ValidString(key) || (key != "page" && key != "size") || len(entries) != 1 {
			return owneradmission.AccountListQuery{}, invalid
		}
		text := entries[0]
		number, err := strconv.ParseInt(text, 10, 32)
		if err != nil || !utf8.ValidString(text) || strconv.FormatInt(number, 10) != text || number < 0 {
			return owneradmission.AccountListQuery{}, invalid
		}
		if key == "page" {
			if number > math.MaxInt32 {
				return owneradmission.AccountListQuery{}, invalid
			}
			result.Page = number
		} else {
			if number < 1 || number > 100 {
				return owneradmission.AccountListQuery{}, invalid
			}
			result.Size = int32(number)
		}
	}
	return result, nil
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
