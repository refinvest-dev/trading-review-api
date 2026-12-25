// Package httpinput reads bounded HTTP input the way every internal owner operation does. It is
// technology only: it authenticates nobody and knows no operation, and its callers name the errors.
package httpinput

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/refinvest-dev/trading-review-api/internal/platform/strictjson"
)

var (
	// ErrServiceCredential is an Authorization header that is not one Bearer credential.
	ErrServiceCredential = errors.New("invalid service credential header")
	// ErrDelegationHeader is a user delegation header that is not one compact value.
	ErrDelegationHeader = errors.New("invalid user delegation header")
	ErrInvalidBody      = errors.New("invalid request body")
	// ErrDeadlineUnsupported is a connection whose body read cannot be bounded.
	ErrDeadlineUnsupported = errors.New("request body deadline unavailable")
)

// Credentials reads the service credential and the user delegation. Neither is verified.
func Credentials(headers http.Header) (credential, delegation string, err error) {
	authorization, ok := SingleHeader(headers, "Authorization", 135)
	scheme, credential, separated := strings.Cut(authorization, " ")
	if !ok || !separated || !strings.EqualFold(scheme, "Bearer") || credential == "" || strings.ContainsAny(credential, " \t,\r\n") {
		return "", "", ErrServiceCredential
	}
	delegation, ok = SingleHeader(headers, "X-RefInvest-User-Delegation", 4096)
	if !ok || delegation == "" || strings.ContainsAny(delegation, " \t,\r\n") {
		return "", "", ErrDelegationHeader
	}
	return credential, delegation, nil
}

// SingleHeader is the value of a header that appears exactly once and within maximum bytes.
func SingleHeader(headers http.Header, name string, maximum int) (string, bool) {
	keys, count, value := 0, 0, ""
	for key, entries := range headers {
		if !strings.EqualFold(key, name) {
			continue
		}
		keys++
		for _, entry := range entries {
			count++
			if count > 1 || len(entry) > maximum {
				return "", false
			}
			value = entry
		}
	}
	return value, keys == 1 && count == 1
}

// WithinRequestBudget bounds the request target to 256 bytes and the header block to 16 KiB.
func WithinRequestBudget(r *http.Request) bool {
	if len(r.URL.RequestURI()) > 256 {
		return false
	}
	size := len(r.Host)
	for name, values := range r.Header {
		for _, value := range values {
			if len(name) > 16<<10 || len(value) > 16<<10 || size > (16<<10)-len(name)-len(value) {
				return false
			}
			size += len(name) + len(value)
		}
	}
	return size <= 16<<10
}

// ListPagination applies one URL decode and defaults for omitted keys.
// A caller that forbids a bare question mark also checks URL.ForceQuery.
func ListPagination(raw string) (page int64, size int32, ok bool) {
	page, size, _, ok = FilteredPagination(raw)
	return page, size, ok
}

// FilteredPagination also accepts each named filter once. filters holds those the query has, also an empty one;
// the caller checks their values.
func FilteredPagination(raw string, names ...string) (page int64, size int32, filters map[string]string, ok bool) {
	if raw != "" {
		for _, part := range strings.Split(raw, "&") {
			if part == "" || !strings.Contains(part, "=") {
				return 0, 0, nil, false
			}
		}
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return 0, 0, nil, false
	}

	size, filters = 20, map[string]string{}
	for key, entries := range values {
		filter := slices.Contains(names, key)
		if !utf8.ValidString(key) || (key != "page" && key != "size" && !filter) || len(entries) != 1 {
			return 0, 0, nil, false
		}

		text := entries[0]
		if filter {
			filters[key] = text
			continue
		}
		number, err := strconv.ParseInt(text, 10, 32)
		if err != nil || !utf8.ValidString(text) || strconv.FormatInt(number, 10) != text || number < 0 {
			return 0, 0, nil, false
		}
		if key == "page" {
			page = number
		} else {
			if number < 1 || number > 100 {
				return 0, 0, nil, false
			}
			size = int32(number)
		}
	}
	return page, size, filters, true
}

// JSONObject reads a bounded application/json object within the deadline of ctx. Unregistered and
// duplicate fields are refused; the caller checks which are required.
func JSONObject(ctx context.Context, w http.ResponseWriter, r *http.Request, maxBytes int64, fields ...string) (map[string]json.RawMessage, error) {
	rawType, ok := SingleHeader(r.Header, "Content-Type", 128)
	media, params, err := mime.ParseMediaType(rawType)
	if !ok || err != nil || media != "application/json" ||
		(len(params) != 0 && (len(params) != 1 || !strings.EqualFold(params["charset"], "utf-8"))) ||
		r.Body == nil || r.ContentLength > maxBytes || len(r.Trailer) != 0 {
		return nil, ErrInvalidBody
	}
	for name := range r.Header {
		if strings.EqualFold(name, "Content-Encoding") || strings.EqualFold(name, "Trailer") {
			return nil, ErrInvalidBody
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	deadline, _ := ctx.Deadline()
	if err := http.NewResponseController(w).SetReadDeadline(deadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return nil, ErrDeadlineUnsupported
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBytes))
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return nil, context.DeadlineExceeded
	}
	if err != nil || len(r.Trailer) != 0 {
		return nil, ErrInvalidBody
	}

	object, err := strictjson.Object(body, fields...)
	if err != nil {
		return nil, ErrInvalidBody
	}
	return object, nil
}
