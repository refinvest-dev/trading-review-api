package ownerquery

import (
	"net/http"
	"strconv"
	"strings"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
)

func resourceID(r *http.Request, id string) (string, error) {
	value, err := strconv.ParseInt(id, 10, 64)
	if err != nil || value <= 0 || strconv.FormatInt(value, 10) != id ||
		r.URL.EscapedPath() != r.URL.Path || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" ||
		hasBody(r) || len(r.Trailer) != 0 {
		return "", query.ErrInvalidArgument
	}
	for name := range r.Header {
		if strings.EqualFold(name, "Content-Encoding") {
			return "", query.ErrInvalidArgument
		}
	}
	return id, nil
}

func hasBody(r *http.Request) bool {
	return r.ContentLength != 0 || len(r.TransferEncoding) != 0 || r.Body != nil && r.Body != http.NoBody
}

func listPagination(raw string) (int64, int32, error) {
	page, size, ok := ownertransport.ParseListPagination(raw)
	if !ok {
		return 0, 0, query.ErrInvalidArgument
	}
	return page, size, nil
}
