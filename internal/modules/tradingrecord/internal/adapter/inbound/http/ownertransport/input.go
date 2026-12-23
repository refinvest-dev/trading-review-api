// Package ownertransport names the Record errors of the shared HTTP framing for owner operations.
package ownertransport

import (
	"errors"
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/httpinput"
)

func ReadCredentials(headers http.Header) (owneradmission.Request, error) {
	credential, delegation, err := httpinput.Credentials(headers)
	switch {
	case errors.Is(err, httpinput.ErrDelegationHeader):
		return owneradmission.Request{}, owneradmission.ErrDelegation
	case err != nil:
		return owneradmission.Request{}, owneradmission.ErrService
	}
	return owneradmission.Request{ServiceCredential: credential, Delegation: delegation}, nil
}

func SingleHeader(headers http.Header, name string, maximum int) (string, bool) {
	return httpinput.SingleHeader(headers, name, maximum)
}

func WithinRequestBudget(r *http.Request) bool {
	return httpinput.WithinRequestBudget(r)
}
