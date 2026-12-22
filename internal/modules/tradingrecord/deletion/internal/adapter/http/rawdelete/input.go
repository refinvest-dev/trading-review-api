package rawdelete

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
)

var (
	errInvalidInput = errors.New("invalid Raw-only deletion request")
	errInvalidKey   = errors.New("invalid Raw-only deletion key")
)

// readInput accepts only a canonical positive int64 path ID, no query, body or
// encoded path, and exactly one Idempotency-Key.
func readInput(r *http.Request, id string) (artifactdelete.Input, error) {
	value, err := strconv.ParseInt(id, 10, 64)
	if err != nil || value <= 0 || strconv.FormatInt(value, 10) != id ||
		r.URL.EscapedPath() != r.URL.Path || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" ||
		r.ContentLength != 0 || len(r.TransferEncoding) != 0 || len(r.Trailer) != 0 ||
		r.Body != nil && r.Body != http.NoBody {
		return artifactdelete.Input{}, errInvalidInput
	}
	for name := range r.Header {
		if strings.EqualFold(name, "Content-Encoding") || strings.EqualFold(name, "Trailer") {
			return artifactdelete.Input{}, errInvalidInput
		}
	}

	key, ok := ownertransport.SingleHeader(r.Header, "Idempotency-Key", 128)
	if !ok || !idempotency.ValidKey(key) {
		return artifactdelete.Input{}, errInvalidKey
	}
	return artifactdelete.Input{ArtifactID: value, Key: key}, nil
}
