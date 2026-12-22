package subtreedelete

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
)

type deleteInput struct {
	id  int64
	key string
}

var (
	errInvalidInput = errors.New("invalid subtree deletion request")
	errInvalidKey   = errors.New("invalid subtree deletion key")
)

func readInput(r *http.Request, id string) (deleteInput, error) {
	value, err := strconv.ParseInt(id, 10, 64)
	if err != nil || value <= 0 || strconv.FormatInt(value, 10) != id ||
		r.URL.EscapedPath() != r.URL.Path || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" ||
		r.ContentLength != 0 || len(r.TransferEncoding) != 0 || len(r.Trailer) != 0 ||
		r.Body != nil && r.Body != http.NoBody {
		return deleteInput{}, errInvalidInput
	}
	for name := range r.Header {
		if strings.EqualFold(name, "Content-Encoding") || strings.EqualFold(name, "Trailer") {
			return deleteInput{}, errInvalidInput
		}
	}

	key, ok := ownertransport.SingleHeader(r.Header, "Idempotency-Key", 128)
	if !ok || !idempotency.ValidKey(key) {
		return deleteInput{}, errInvalidKey
	}
	return deleteInput{id: value, key: key}, nil
}
