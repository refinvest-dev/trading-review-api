// Package importretry exposes the trusted, in-process admission of RetryTradingImportSession (ADR-110).
// It is not an HTTP DTO; transport adapters translate Command and the error values.
package importretry

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
)

// Execute admits one explicit retry and returns the Session as read in the same transaction.
type Execute func(context.Context, Command) (importsession.SessionView, error)

// Command carries values a transport adapter has already verified. Owner and MemberRevision come from the
// delegation and the Core authority result, never from the request. A retry takes no version, zone or file.
type Command struct {
	OwnerID, MemberRevision, SessionID int64
	Key                                string
}

// The two admissions of a Run share the meaning of these outcomes.
var (
	ErrInvalidArgument      = importvalidate.ErrInvalidArgument
	ErrInvalidKey           = importvalidate.ErrInvalidKey
	ErrPayloadConflict      = importvalidate.ErrPayloadConflict
	ErrStateConflict        = importvalidate.ErrStateConflict
	ErrConcurrent           = importvalidate.ErrConcurrent
	ErrVersionUnavailable   = importvalidate.ErrVersionUnavailable
	ErrArtifactDeleted      = importvalidate.ErrArtifactDeleted
	ErrArtifactExpired      = importvalidate.ErrArtifactExpired
	ErrAuthorityDenied      = importvalidate.ErrAuthorityDenied
	ErrAuthorityUnavailable = importvalidate.ErrAuthorityUnavailable
	ErrNotFound             = importsession.ErrNotFound
	ErrDeleted              = importsession.ErrDeleted
	ErrIntegrity            = importsession.ErrIntegrity
	ErrUnavailable          = importsession.ErrUnavailable
)

var (
	// ErrIdentityConflict means the source no longer rebuilds the input of the failed Run.
	ErrIdentityConflict = errors.New("retry input differs from the failed run")
	// ErrOutcomeUnknown is its own value: a client recovers a retry with the retry key.
	ErrOutcomeUnknown = errors.New("retry commit outcome unknown")
)
