package importartifact

import (
	"context"
	"errors"
	"io"
)

// Upload is a trusted in-process entry point. The caller supplies an authorized
// owner and retains ownership of the stream and any read deadline.
type Upload func(context.Context, UploadCommand, io.Reader) (Result, error)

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
	ErrTooLarge        = errors.New("raw artifact exceeds the upload size limit")
	ErrChecksum        = errors.New("raw artifact does not match its declared size or checksum")
	ErrStorage         = errors.New("raw artifact storage unavailable")
	ErrUploadRead      = errors.New("raw artifact stream could not be read")
	ErrCandidateClosed = errors.New("raw upload candidate is closed")
	ErrUploadCleanup   = errors.New("unadopted raw artifact cleanup failed")
)
