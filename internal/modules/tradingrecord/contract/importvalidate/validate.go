// Package importvalidate exposes the trusted, in-process admission of ValidateImportSession (ADR-099).
// It is not an HTTP DTO; transport adapters translate Command and the error values.
package importvalidate

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
)

// Execute admits one validation and returns the Session as read in the same transaction.
type Execute func(context.Context, Command) (importsession.SessionView, error)

// Command carries values a transport adapter has already verified. Owner and MemberRevision come from the
// delegation and the Core authority result, never from the request body.
type Command struct {
	OwnerID, MemberRevision, SessionID int64
	Key                                string
	// Target is the JSON text of an explicit targetVersionSet object exactly as received. It is empty when the
	// request omitted the field or sent null. The Use Case canonicalizes it; an omitted target and an explicit
	// one never share a fingerprint.
	Target string
}

var (
	ErrInvalidArgument      = errors.New("invalid validation admission input")
	ErrInvalidKey           = errors.New("invalid validation admission key")
	ErrRequestInvalid       = errors.New("validation input does not satisfy the request contract")
	ErrPayloadConflict      = errors.New("validation key payload conflict")
	ErrStateConflict        = errors.New("import session state does not accept validation")
	ErrRoleConflict         = errors.New("more than one artifact for a required role")
	ErrConcurrent           = errors.New("import session changed concurrently")
	ErrVersionUnavailable   = errors.New("pinned version is not available")
	ErrMissingArtifact      = errors.New("required source artifact is missing")
	ErrArtifactDeleted      = errors.New("source artifact is no longer available")
	ErrArtifactExpired      = errors.New("source artifact raw bytes have expired")
	ErrAuthorityDenied      = errors.New("validation member access denied")
	ErrAuthorityUnavailable = errors.New("validation member authority unavailable")
	ErrOutcomeUnknown       = errors.New("validation commit outcome unknown")
	ErrNotFound             = importsession.ErrNotFound
	ErrDeleted              = importsession.ErrDeleted
	ErrIntegrity            = importsession.ErrIntegrity
	ErrUnavailable          = importsession.ErrUnavailable
)
