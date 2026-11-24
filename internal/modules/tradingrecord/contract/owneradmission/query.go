// Package owneradmission is the authenticated two-query ingress contract, not an HTTP DTO.
package owneradmission

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
)

var (
	ErrConfig               = errors.New("invalid owner admission configuration")
	ErrService              = errors.New("service authentication failed")
	ErrDelegation           = errors.New("user delegation invalid")
	ErrForbidden            = errors.New("caller not allowed")
	ErrMemberDenied         = errors.New("member access denied")
	ErrAuthorityUnavailable = errors.New("authority unavailable")
	ErrUnavailable          = errors.New("owner admission unavailable")
)

// Credentials must come from the future strict HTTP header adapter. There is no raw owner override.
type Request struct {
	ServiceCredential string `json:"-"`
	Delegation        string `json:"-"`
	ResourceID        string `json:"resourceId"`
}

func (Request) String() string     { return "OwnerAdmissionRequest(redacted)" }
func (r Request) GoString() string { return r.String() }

// Only the two ADR-086 metadata reads are authorized. List/command/Worker cannot reuse this capability.
type Queries interface {
	Account(context.Context, Request) (ownerquery.Account, error)
	Book(context.Context, Request) (ownerquery.Book, error)
}
