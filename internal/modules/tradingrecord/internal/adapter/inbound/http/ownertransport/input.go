// Package ownertransport handles shared HTTP framing for owner operations.
package ownertransport

import (
	"net/http"
	"strings"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

func ReadCredentials(headers http.Header) (owneradmission.Request, error) {
	authorization, ok := SingleHeader(headers, "Authorization", 135)
	scheme, credential, separated := strings.Cut(authorization, " ")
	if !ok || !separated || !strings.EqualFold(scheme, "Bearer") || credential == "" || strings.ContainsAny(credential, " \t,\r\n") {
		return owneradmission.Request{}, owneradmission.ErrService
	}
	delegation, ok := SingleHeader(headers, "X-RefInvest-User-Delegation", 4096)
	if !ok || delegation == "" || strings.ContainsAny(delegation, " \t,\r\n") {
		return owneradmission.Request{}, owneradmission.ErrDelegation
	}
	return owneradmission.Request{ServiceCredential: credential, Delegation: delegation}, nil
}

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
