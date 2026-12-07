package bookdelete

import (
	"net/http"
	"strconv"
	"strings"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
)

func readInput(r *http.Request, id string) (command.Input, error) {
	value, err := strconv.ParseInt(id, 10, 64)
	if err != nil || value <= 0 || strconv.FormatInt(value, 10) != id ||
		r.URL.EscapedPath() != r.URL.Path || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" ||
		r.ContentLength != 0 || len(r.TransferEncoding) != 0 || len(r.Trailer) != 0 ||
		r.Body != nil && r.Body != http.NoBody {
		return command.Input{}, command.ErrInvalidArgument
	}
	for name := range r.Header {
		if strings.EqualFold(name, "Content-Encoding") || strings.EqualFold(name, "Trailer") {
			return command.Input{}, command.ErrInvalidArgument
		}
	}

	key, ok := ownertransport.SingleHeader(r.Header, "Idempotency-Key", 128)
	if !ok || !idempotency.ValidKey(key) {
		return command.Input{}, command.ErrInvalidKey
	}
	return command.Input{BookID: id, Key: key}, nil
}
