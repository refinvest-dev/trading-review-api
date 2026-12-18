package bootstrap

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
)

const uploadKeyBytes = 32

type importUploadKey struct {
	version string
	aead    cipher.AEAD
}

func readImportUploadKey(path, version string) (importUploadKey, error) {
	var key importUploadKey
	raw, err := readSecretFile(path)
	if err != nil {
		return key, err
	}
	defer clear(raw)

	block, err := aes.NewCipher(raw)
	if err != nil {
		return key, errOwnerRuntime
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return key, errOwnerRuntime
	}
	return importUploadKey{version: version, aead: aead}, nil
}

// readSecretFile returns the 32 bytes of a private regular file. The caller clears them.
func readSecretFile(path string) ([]byte, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, errOwnerRuntime
	}
	defer root.Close()

	name := filepath.Base(path)
	before, err := root.Lstat(name)
	if err != nil || !validImportUploadKeyFile(before) {
		return nil, errOwnerRuntime
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, errOwnerRuntime
	}
	defer file.Close()

	opened, err := file.Stat()
	if err != nil || !validImportUploadKeyFile(opened) || !os.SameFile(before, opened) {
		return nil, errOwnerRuntime
	}
	var raw [uploadKeyBytes + 1]byte
	defer clear(raw[:])
	if n, err := io.ReadFull(file, raw[:]); n != uploadKeyBytes || err != io.ErrUnexpectedEOF {
		return nil, errOwnerRuntime
	}

	return append([]byte(nil), raw[:uploadKeyBytes]...), nil
}

func validImportUploadKeyFile(info fs.FileInfo) bool {
	return info.Mode().IsRegular() && info.Size() == uploadKeyBytes &&
		(goruntime.GOOS == "windows" || info.Mode().Perm()&0o077 == 0)
}

func (key importUploadKey) wrap(ctx context.Context, artifactID int64, dek []byte) (string, []byte, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	if artifactID <= 0 || len(dek) != uploadKeyBytes {
		return "", nil, importartifact.ErrStorage
	}

	// Core envelope: nonce || ciphertext || tag, with decimal artifact ID as AAD.
	return key.version, key.aead.Seal(nil, nil, dek, strconv.AppendInt(nil, artifactID, 10)), nil
}

func (key importUploadKey) unwrap(ctx context.Context, artifactID int64, version string, envelope []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if artifactID <= 0 || version != key.version || len(envelope) != uploadKeyBytes+key.aead.Overhead() {
		return nil, importartifact.ErrStorage
	}
	dek, err := key.aead.Open(nil, nil, envelope, strconv.AppendInt(nil, artifactID, 10))
	if err != nil {
		return nil, importartifact.ErrStorage
	}
	return dek, nil
}
