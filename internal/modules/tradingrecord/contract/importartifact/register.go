// Package importartifact exposes trusted, in-process registration of verified raw Objects.
package importartifact

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
)

type Register func(context.Context, Command) (Result, error)

type Command struct {
	Key    string
	Object VerifiedObject
}

// VerifiedObject is supplied by trusted preparation code after verifying the encrypted Object.
// The candidate ID is allocated before storage; the Session binding is captured before external I/O.
type VerifiedObject struct {
	OwnerID, BookID, SessionID    string
	ArtifactID, SessionGeneration int64
	Role, ContentType             string
	ByteSize                      int64
	SHA256, DialectCandidate      string
	ObjectKey, KeyVersion         string
	WrappedDEK                    []byte
}

type Result struct {
	Artifact importsession.ArtifactView
	Created  bool
}

var (
	ErrInvalidArgument = errors.New("invalid artifact registration input")
	ErrInvalidKey      = errors.New("invalid artifact registration key")
	ErrPayloadConflict = errors.New("artifact key payload conflict")
	ErrStateConflict   = errors.New("import session does not accept artifacts")
	ErrScopeChanged    = errors.New("artifact candidate belongs to an older session generation")
	ErrRoleConflict    = errors.New("artifact role already has different content")
	ErrArtifactDeleted = errors.New("source artifact is no longer available")
	ErrOutcomeUnknown  = errors.New("artifact registration commit outcome unknown")
	ErrNotFound        = importsession.ErrNotFound
	ErrDeleted         = importsession.ErrDeleted
	ErrIntegrity       = importsession.ErrIntegrity
	ErrUnavailable     = importsession.ErrUnavailable
)
