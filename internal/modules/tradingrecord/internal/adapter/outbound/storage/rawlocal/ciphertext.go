package rawlocal

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
)

const (
	magic      = "RIA1"
	nonceSize  = 12
	tagSize    = 16
	dekSize    = 32
	headerSize = len(magic) + nonceSize
)

func (s *Store) encrypt(ctx context.Context, id int64, data []byte) ([headerSize]byte, []byte, string, []byte, error) {
	var header [headerSize]byte
	var dek [dekSize]byte
	defer clear(dek[:])
	_, err := rand.Read(dek[:])
	if err != nil {
		return header, nil, "", nil, importartifact.ErrStorage
	}
	copy(header[:], magic)
	if _, err := rand.Read(header[len(magic):]); err != nil {
		return header, nil, "", nil, importartifact.ErrStorage
	}
	version, wrapped, err := s.wrap(ctx, id, dek[:])
	if err != nil || len(wrapped) != nonceSize+dekSize+tagSize {
		return header, nil, "", nil, storageError(ctx)
	}
	gcm, err := artifactGCM(dek[:])
	if err != nil {
		return header, nil, "", nil, importartifact.ErrStorage
	}
	encrypted := gcm.Seal(data[:0], header[len(magic):], data, artifactAAD(id))
	return header, encrypted, version, wrapped, nil
}

func (s *Store) writeStage(key string, header [headerSize]byte, encrypted []byte) (err error) {
	file, err := s.root.OpenFile(key, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, file.Close())
		if err != nil {
			s.removeStage(key)
		}
	}()
	if _, err := file.Write(header[:]); err != nil {
		return err
	}
	if _, err := file.Write(encrypted); err != nil {
		return err
	}
	return file.Sync()
}

func (s *Store) verifyStage(ctx context.Context, stage string, input storage.RawCandidate, data []byte, object importing.RawObject) error {
	file, err := s.root.Open(stage)
	if err != nil {
		return importartifact.ErrStorage
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() != int64(headerSize+len(data)) {
		return importartifact.ErrStorage
	}
	var header [headerSize]byte
	if _, err := io.ReadFull(file, header[:]); err != nil || string(header[:len(magic)]) != magic {
		return importartifact.ErrStorage
	}
	if _, err := io.ReadFull(file, data); err != nil {
		return importartifact.ErrStorage
	}

	dek, err := s.unwrap(ctx, input.ArtifactID, object.KeyVersion, object.WrappedDEK)
	defer clear(dek)
	if err != nil || len(dek) != dekSize {
		return storageError(ctx)
	}
	gcm, err := artifactGCM(dek)
	if err != nil {
		return importartifact.ErrStorage
	}
	plaintext, err := gcm.Open(data[:0], header[len(magic):], data, artifactAAD(input.ArtifactID))
	if err != nil || int64(len(plaintext)) != input.Content.ByteSize || !hasSHA256(plaintext, input.Content.SHA256) {
		return storageError(ctx)
	}
	return nil
}

func artifactGCM(dek []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(dek)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func artifactAAD(id int64) []byte { return strconv.AppendInt(nil, id, 10) }

type checkedReader struct {
	ctx      context.Context
	source   io.Reader
	empty    int
	terminal error
}

func (r *checkedReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if r.terminal != nil {
		return 0, r.terminal
	}
	n, err := r.source.Read(p[:min(len(p), 64*1024)])
	r.terminal = err
	if n < 0 || n > min(len(p), 64*1024) {
		return 0, io.ErrNoProgress
	}
	if n != 0 || err != nil {
		r.empty = 0
	} else {
		r.empty++
		if r.empty >= 100 {
			return 0, io.ErrNoProgress
		}
	}
	return n, err
}

func readVerifiedPayload(ctx context.Context, source io.Reader, data []byte, sha string) error {
	reader := &checkedReader{ctx: ctx, source: source}
	if _, err := io.ReadFull(reader, data); err != nil {
		if cause := ctx.Err(); cause != nil {
			return cause
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return importartifact.ErrChecksum
		}
		return importartifact.ErrUploadRead
	}
	var excess [1]byte
	n, err := io.ReadFull(reader, excess[:])
	if cause := ctx.Err(); cause != nil {
		return cause
	}
	if n != 0 {
		if int64(len(data)) == importing.MaxRawArtifactBytes {
			return importartifact.ErrTooLarge
		}
		return importartifact.ErrChecksum
	}
	if err != io.EOF {
		return importartifact.ErrUploadRead
	}
	if !hasSHA256(data, sha) {
		return importartifact.ErrChecksum
	}
	return nil
}

func hasSHA256(data []byte, expected string) bool {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]) == expected
}

func storageError(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return importartifact.ErrStorage
}
