package ownerquery

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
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

// listPagination is shared grammar, not a shared business Query or authorization capability.
func listPagination(raw string) (int64, int32, error) {
	invalid := query.ErrInvalidArgument
	if raw != "" {
		for _, part := range strings.Split(raw, "&") {
			if part == "" || !strings.Contains(part, "=") {
				return 0, 0, invalid
			}
		}
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return 0, 0, invalid
	}

	var page int64
	size := int32(20)
	for key, entries := range values {
		if !utf8.ValidString(key) || (key != "page" && key != "size") || len(entries) != 1 {
			return 0, 0, invalid
		}
		text := entries[0]
		number, err := strconv.ParseInt(text, 10, 32)
		if err != nil || !utf8.ValidString(text) || strconv.FormatInt(number, 10) != text || number < 0 {
			return 0, 0, invalid
		}
		if key == "page" {
			page = number
		} else {
			if number < 1 || number > 100 {
				return 0, 0, invalid
			}
			size = int32(number)
		}
	}
	return page, size, nil
}
