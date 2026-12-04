package importartifact

import (
	"context"
	"errors"
	"io"
)

// Upload takes the Member revision from the caller's verified upload authority
// response. The caller owns the stream and its read deadline.
type Upload func(ctx context.Context, cmd UploadCommand, memberRevision int64, source io.Reader) (Result, error)

type UploadCommand struct {
	OwnerID, BookID, SessionID string
	Key                        string
	Role, ContentType          string
	ByteSize                   int64
	SHA256, DialectCandidate   string
}

type RecoverCandidates func(context.Context, int) (int, error)

type UploadCapabilities struct {
	Upload            Upload
	SweepDiscarded    func(context.Context, int) (int, error)
	RecoverCandidates RecoverCandidates
	Close             func() error
}

var (
	ErrTooLarge             = errors.New("raw artifact exceeds the upload size limit")
	ErrChecksum             = errors.New("raw artifact does not match its declared size or checksum")
	ErrStorage              = errors.New("raw artifact storage unavailable")
	ErrUploadRead           = errors.New("raw artifact stream could not be read")
	ErrCandidateClosed      = errors.New("raw upload candidate is closed")
	ErrUploadCleanup        = errors.New("unadopted raw artifact cleanup failed")
	ErrAuthorityDenied      = errors.New("artifact upload member access denied")
	ErrAuthorityUnavailable = errors.New("artifact upload member authority unavailable")
)
