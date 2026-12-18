package rawlocal

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
)

var _ storage.RawObjectReader = (*Reader)(nil)

// Reader decrypts published objects. It cannot write, discard or sweep through this type.
type Reader struct {
	files  *Files
	slots  chan struct{}
	unwrap func(context.Context, int64, string, []byte) ([]byte, error)
}

// OpenReader requires an already prepared root. Each open body holds one of maxConcurrent slots.
func OpenReader(rootPath, expectedID string, maxConcurrent int,
	unwrap func(context.Context, int64, string, []byte) ([]byte, error),
) (*Reader, error) {
	if maxConcurrent <= 0 || unwrap == nil {
		return nil, importartifact.ErrInvalidArgument
	}
	files, err := OpenRecovery(rootPath, expectedID)
	if err != nil {
		return nil, err
	}
	return &Reader{files: files, slots: make(chan struct{}, maxConcurrent), unwrap: unwrap}, nil
}

func (r *Reader) Close() error { return r.files.Close() }

func (r *Reader) Exists(ctx context.Context, objectKey string) (bool, error) {
	if _, _, ok := objectParts(objectKey); !ok {
		return false, importartifact.ErrStorage
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	info, err := r.files.root.Lstat(objectKey)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return false, importartifact.ErrStorage
	}
	return true, nil
}

func (r *Reader) Read(ctx context.Context, request storage.RawReadRequest) (io.ReadCloser, error) {
	if _, _, ok := objectParts(request.ObjectKey); !ok || request.ArtifactID <= 0 ||
		request.ByteSize <= 0 || request.ByteSize > importing.MaxRawArtifactBytes {
		return nil, importartifact.ErrStorage
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r.slots <- struct{}{}:
	}

	data, plaintext, err := r.decrypt(ctx, request)
	if err != nil {
		clear(data)
		<-r.slots
		return nil, err
	}
	return &plaintextBody{source: bytes.NewReader(plaintext), data: data, release: func() { <-r.slots }}, nil
}

// decrypt returns the whole buffer for clearing together with the plaintext inside it.
func (r *Reader) decrypt(ctx context.Context, request storage.RawReadRequest) (data, plaintext []byte, err error) {
	info, err := r.files.root.Lstat(request.ObjectKey)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(headerSize+tagSize)+request.ByteSize {
		return nil, nil, importartifact.ErrStorage
	}
	file, err := r.files.root.Open(request.ObjectKey)
	if err != nil {
		return nil, nil, importartifact.ErrStorage
	}
	defer file.Close()

	var header [headerSize]byte
	if _, err := io.ReadFull(file, header[:]); err != nil || string(header[:len(magic)]) != magic {
		return nil, nil, importartifact.ErrStorage
	}
	data = make([]byte, int(request.ByteSize)+tagSize)
	if _, err := io.ReadFull(file, data); err != nil {
		return data, nil, importartifact.ErrStorage
	}

	dek, err := r.unwrap(ctx, request.ArtifactID, request.KeyVersion, request.WrappedDEK)
	defer clear(dek)
	if err != nil || len(dek) != dekSize {
		return data, nil, storageError(ctx)
	}
	gcm, err := artifactGCM(dek)
	if err != nil {
		return data, nil, importartifact.ErrStorage
	}
	plaintext, err = gcm.Open(data[:0], header[len(magic):], data, artifactAAD(request.ArtifactID))
	if err != nil || int64(len(plaintext)) != request.ByteSize || !hasSHA256(plaintext, request.SHA256) {
		return data, nil, storageError(ctx)
	}
	return data, plaintext, nil
}

type plaintextBody struct {
	source  *bytes.Reader
	data    []byte
	release func()
}

func (b *plaintextBody) Read(p []byte) (int, error) {
	if b.source == nil {
		return 0, fs.ErrClosed
	}
	return b.source.Read(p)
}

// Close is safe to call twice; it is not safe to call while another goroutine reads.
func (b *plaintextBody) Close() error {
	if b.source == nil {
		return nil
	}
	b.source = nil
	clear(b.data)
	b.release()
	return nil
}
