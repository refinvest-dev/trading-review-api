package ownerquery

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
)

func readCredentials(headers http.Header) (owneradmission.Request, error) {
	authorization, ok := single(headers, "Authorization", 135)
	scheme, credential, separated := strings.Cut(authorization, " ")
	if !ok || !separated || !strings.EqualFold(scheme, "Bearer") || credential == "" || strings.ContainsAny(credential, " \t,\r\n") {
		return owneradmission.Request{}, owneradmission.ErrService
	}
	delegation, ok := single(headers, "X-RefInvest-User-Delegation", 4096)
	if !ok || delegation == "" || strings.ContainsAny(delegation, " \t,\r\n") {
		return owneradmission.Request{}, owneradmission.ErrDelegation
	}
	return owneradmission.Request{ServiceCredential: credential, Delegation: delegation}, nil
}

func single(headers http.Header, name string, maximum int) (string, bool) {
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

func withinBudget(r *http.Request) bool {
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
