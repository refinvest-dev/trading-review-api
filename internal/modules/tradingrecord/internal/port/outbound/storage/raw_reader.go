package storage

import (
	"context"
	"io"
)

type RawReadRequest struct {
	ArtifactID int64
	ObjectKey  string
	KeyVersion string
	WrappedDEK []byte
	SHA256     string
	ByteSize   int64
}

// RawObjectReader reads published raw objects without any ability to change them.
type RawObjectReader interface {
	// Exists reports false only when the object is definitely absent.
	Exists(ctx context.Context, objectKey string) (bool, error)
	// Read returns plaintext that already matched the size and digest. Close releases its buffer.
	Read(context.Context, RawReadRequest) (io.ReadCloser, error)
}
