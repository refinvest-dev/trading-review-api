// Package rawlocal stores private RIA1 ciphertext on a prepared local filesystem.
package rawlocal

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/rawartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
)

const (
	objectsDir = "objects"
	stagingDir = "go-upload-staging"
	discardDir = "go-upload-discard"
	locksDir   = "go-upload-locks"
)

type Files struct {
	root      *os.Root
	storageID string
}

type Store struct {
	*Files
	observeCleanup func(error)
	slots          chan struct{}
	wrap           func(context.Context, int64, []byte) (string, []byte, error)
	unwrap         func(context.Context, int64, string, []byte) ([]byte, error)
}

func Open(rootPath string, maxConcurrent int,
	wrap func(context.Context, int64, []byte) (string, []byte, error),
	unwrap func(context.Context, int64, string, []byte) ([]byte, error), observeCleanup func(error)) (*Store, error) {
	if !filepath.IsAbs(rootPath) || maxConcurrent <= 0 || wrap == nil || unwrap == nil || observeCleanup == nil {
		return nil, importartifact.ErrInvalidArgument
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, importartifact.ErrStorage
	}
	for _, directory := range []string{objectsDir, stagingDir, discardDir, locksDir} {
		if err := ensureDirectory(root, directory); err != nil {
			_ = root.Close()
			return nil, importartifact.ErrStorage
		}
	}
	storageID, err := openStorageID(root)
	if err != nil {
		_ = root.Close()
		return nil, importartifact.ErrStorage
	}
	return &Store{Files: &Files{root: root, storageID: storageID}, slots: make(chan struct{}, maxConcurrent), wrap: wrap, unwrap: unwrap, observeCleanup: observeCleanup}, nil
}

// OpenPrepared uses the same root and identity checks as the recovery worker.
func OpenPrepared(rootPath, expectedID string, maxConcurrent int,
	wrap func(context.Context, int64, []byte) (string, []byte, error),
	unwrap func(context.Context, int64, string, []byte) ([]byte, error), observeCleanup func(error),
) (*Store, error) {
	if maxConcurrent <= 0 || wrap == nil || unwrap == nil || observeCleanup == nil {
		return nil, importartifact.ErrInvalidArgument
	}
	files, err := OpenRecovery(rootPath, expectedID)
	if err != nil {
		return nil, err
	}
	return &Store{Files: files, slots: make(chan struct{}, maxConcurrent), wrap: wrap, unwrap: unwrap, observeCleanup: observeCleanup}, nil
}

func (s *Files) StorageID() string { return s.storageID }

// Reserve creates an empty staging inode only after the journal commits. The
// same lock prevents recovery removing the row before this inode is created.
func (s *Store) Reserve(ctx context.Context, sessionID ident.SessionID, role string, record func(context.Context, string) error) (string, error) {
	if record == nil {
		return "", importartifact.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	id, err := newObjectID()
	if err != nil {
		return "", importartifact.ErrStorage
	}
	directory := slotDirectory(sessionID, role)
	key := path.Join(directory, id)
	lock, err := s.lockPublication(ctx, key)
	if err != nil {
		return "", storageError(ctx)
	}
	defer lock.Close()
	if err := record(ctx, key); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return key, err
	}

	stage := path.Join(stagingDir, path.Base(directory)+"-"+id)
	file, err := s.root.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return key, importartifact.ErrStorage
	}
	if err := file.Close(); err != nil {
		s.removeStage(stage)
		return key, importartifact.ErrStorage
	}
	return key, nil
}

func (s *Files) Close() error {
	if err := s.root.Close(); err != nil {
		return importartifact.ErrStorage
	}
	return nil
}

func (s *Store) Prepare(ctx context.Context, input storage.RawCandidate, source io.Reader) (rawartifact.Object, error) {
	if input.SessionID <= 0 || input.ArtifactID <= 0 || !input.Content.Valid() || source == nil {
		return rawartifact.Object{}, importartifact.ErrInvalidArgument
	}
	select {
	case <-ctx.Done():
		return rawartifact.Object{}, ctx.Err()
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	}

	if err := ctx.Err(); err != nil {
		return rawartifact.Object{}, err
	}

	data := make([]byte, int(input.Content.ByteSize), int(input.Content.ByteSize)+tagSize)
	defer clear(data[:cap(data)])
	if err := readVerifiedPayload(ctx, source, data, input.Content.SHA256); err != nil {
		return rawartifact.Object{}, err
	}
	return s.encryptAndPublish(ctx, input, data)
}

func (s *Store) encryptAndPublish(ctx context.Context, input storage.RawCandidate, data []byte) (rawartifact.Object, error) {
	scope, id, ok := objectParts(input.ObjectKey)
	directory := slotDirectory(input.SessionID, input.Content.Role)
	if !ok || directory != path.Dir(input.ObjectKey) {
		return rawartifact.Object{}, importartifact.ErrInvalidArgument
	}

	header, encrypted, keyVersion, wrapped, err := s.encrypt(ctx, input.ArtifactID, data)
	if err != nil {
		return rawartifact.Object{}, err
	}
	object := rawartifact.Object{Key: input.ObjectKey, KeyVersion: keyVersion, WrappedDEK: wrapped}
	if !object.Valid() {
		return rawartifact.Object{}, importartifact.ErrStorage
	}

	lock, err := s.lockPublication(ctx, object.Key)
	if err != nil {
		return rawartifact.Object{}, storageError(ctx)
	}
	defer lock.Close()

	stage := path.Join(stagingDir, scope+"-"+id)
	info, err := s.root.Lstat(stage)
	if err != nil || !info.Mode().IsRegular() {
		return rawartifact.Object{}, importartifact.ErrStorage
	}
	if err := s.writeStage(stage, header, encrypted); err != nil {
		return rawartifact.Object{}, importartifact.ErrStorage
	}
	// In the event of a process interruption the staged ciphertext remains private.
	defer s.removeStage(stage)

	if err := s.verifyStage(ctx, stage, input, encrypted, object); err != nil {
		return rawartifact.Object{}, err
	}
	if err := ctx.Err(); err != nil {
		return rawartifact.Object{}, err
	}

	// Link publishes the verified inode without replacing an existing Object.
	if err := ensureDirectory(s.root, directory); err != nil {
		return rawartifact.Object{}, importartifact.ErrStorage
	}
	if err := s.root.Link(stage, object.Key); err != nil {
		return rawartifact.Object{}, importartifact.ErrStorage
	}
	return object, nil
}

func (s *Store) removeStage(stage string) {
	if err := s.root.Remove(stage); err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.observeCleanup(importartifact.ErrUploadCleanup)
	}
}

// Discard moves an Object known to be unadopted into a private retry area before removing it.
func (s *Files) Discard(ctx context.Context, key string) error {
	scope, id, ok := objectParts(key)
	if !ok {
		return importartifact.ErrUploadCleanup
	}
	lock, err := s.lockPublication(ctx, key)
	if err != nil {
		return importartifact.ErrUploadCleanup
	}
	defer lock.Close()
	if !s.sameStorageLayout() {
		return importartifact.ErrUploadCleanup
	}

	stage := path.Join(stagingDir, scope+"-"+id)
	quarantine := path.Join(discardDir, scope+"-"+id)
	if info, err := s.root.Lstat(path.Dir(key)); err == nil && !info.IsDir() || err != nil && !errors.Is(err, fs.ErrNotExist) {
		return importartifact.ErrUploadCleanup
	}
	for _, filename := range []string{stage, key, quarantine} {
		info, err := s.root.Lstat(filename)
		if err == nil && !info.Mode().IsRegular() || err != nil && !errors.Is(err, fs.ErrNotExist) {
			return importartifact.ErrUploadCleanup
		}
	}

	// Unlink the only publish source first, with staging writes and Link excluded.
	if err := s.root.Remove(stage); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return importartifact.ErrUploadCleanup
	}
	if err := s.root.Rename(key, quarantine); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return importartifact.ErrUploadCleanup
	}
	if err := s.root.Remove(quarantine); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return importartifact.ErrUploadCleanup
	}
	for _, filename := range []string{stage, key, quarantine} {
		if _, err := s.root.Lstat(filename); !errors.Is(err, fs.ErrNotExist) {
			return importartifact.ErrUploadCleanup
		}
	}
	if !s.sameStorageLayout() {
		return importartifact.ErrUploadCleanup
	}
	return nil
}

// SweepDiscarded retries known discard work, including after a restart. It never scans published
// Objects or workspace files whose admission outcome has not been resolved.
func (s *Files) SweepDiscarded(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		return 0, importartifact.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	dir, err := s.root.Open(discardDir)
	if err != nil {
		return 0, importartifact.ErrUploadCleanup
	}
	entries, err := dir.ReadDir(limit)
	closeErr := dir.Close()
	if (err != nil && !errors.Is(err, io.EOF)) || closeErr != nil {
		return 0, importartifact.ErrUploadCleanup
	}

	removed := 0
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return removed, err
		}
		name := entry.Name()
		if !entry.Type().IsRegular() || len(name) != 101 || name[64] != '-' ||
			!validComponent(name[:64], 64, false) || !validComponent(name[65:], 36, true) {
			return removed, importartifact.ErrUploadCleanup
		}
		if err := s.root.Remove(path.Join(discardDir, name)); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return removed, importartifact.ErrUploadCleanup
		}
		removed++
	}
	return removed, nil
}

func slotDirectory(sessionID ident.SessionID, role string) string {
	digest := sha256.Sum256(fmt.Appendf(nil, "RAW:%d:%s", sessionID, role))
	return path.Join(objectsDir, hex.EncodeToString(digest[:]))
}

func objectParts(key string) (scope string, id string, ok bool) {
	components := strings.Split(key, "/")
	if len(components) != 3 || components[0] != objectsDir ||
		!validComponent(components[1], 64, false) || !validComponent(components[2], 36, true) {
		return "", "", false
	}
	return components[1], components[2], true
}

func validComponent(value string, size int, uuid bool) bool {
	if len(value) != size {
		return false
	}
	for i, ch := range []byte(value) {
		if uuid && (i == 8 || i == 13 || i == 18 || i == 23) {
			if ch != '-' {
				return false
			}
			continue
		}
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return false
		}
	}
	return true
}

func ensureDirectory(root *os.Root, name string) error {
	err := root.Mkdir(name, 0o700)
	if err == nil || !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return importartifact.ErrStorage
	}
	return nil
}

func newObjectID() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	bytes[6] = bytes[6]&0x0f | 0x40
	bytes[8] = bytes[8]&0x3f | 0x80
	value := hex.EncodeToString(bytes[:])
	return value[:8] + "-" + value[8:12] + "-" + value[12:16] + "-" + value[16:20] + "-" + value[20:], nil
}
