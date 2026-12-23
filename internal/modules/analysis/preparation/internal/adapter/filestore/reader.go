package filestore

import (
	"context"
	"io"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/port"
)

var _ port.StoredFiles = (*Reader)(nil)

// Reader reads stored files. It cannot write or remove one through this type.
type Reader struct{ store *Store }

// OpenReader uses an existing directory and only needs to unwrap keys.
func OpenReader(
	rootPath string,
	unwrap func(ctx context.Context, context, version string, wrapped []byte) ([]byte, error),
) (*Reader, error) {
	store, err := open(rootPath, Keys{Unwrap: unwrap})
	if err != nil {
		return nil, err
	}

	return &Reader{store: store}, nil
}

func (r *Reader) Close() { r.store.Close() }

// Present looks at the size and the magic only. Read verifies the content.
func (r *Reader) Present(ctx context.Context, file port.File) (bool, error) {
	name, present, err := r.store.present(ctx, file)
	if err != nil || !present {
		return false, err
	}

	opened, err := r.store.root.Open(name)
	if err != nil {
		return false, ErrStorage
	}
	defer opened.Close()

	var header [len(magic)]byte
	if _, err := io.ReadFull(opened, header[:]); err != nil {
		return false, ErrStorage
	}

	return string(header[:]) == magic, nil
}

// Read returns the whole plaintext after checking its hash. A missing or damaged file is ErrStorage.
func (r *Reader) Read(ctx context.Context, file port.File) ([]byte, error) {
	plaintext, intact, err := r.store.decrypt(ctx, file)
	if err != nil {
		return nil, err
	}
	if !intact {
		return nil, ErrStorage
	}

	return plaintext, nil
}
