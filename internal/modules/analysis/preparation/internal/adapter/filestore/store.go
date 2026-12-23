// Package filestore keeps the encrypted analysis input files in a root that only this service owns.
//
// A file is {root}/{revisionId}/{role}-{sha256 of the plaintext}.json and holds the magic "RIA3", a
// 12-byte nonce and the AES-GCM ciphertext with its tag. Each file has its own data key, and both the file
// and the wrapping of the key are bound to the Revision and role. Temporary files are .building-<digits>.tmp.
// The names are the ones the Revision file cleanup of a deletion recognizes.
package filestore

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/port"
)

const (
	magic         = "RIA3"
	nonceBytes    = 12
	tagBytes      = 16
	overhead      = len(magic) + nonceBytes + tagBytes
	keyBytes      = 32
	wrappedBytes  = nonceBytes + keyBytes + tagBytes
	wrapContext   = "analysis-input:"
	listBatchSize = 128
)

var (
	// ErrStorage hides paths, keys and operating system details.
	ErrStorage = errors.New("analysis input storage failed")

	revisionName  = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	sha256Name    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	publishedName = regexp.MustCompile(`^(ledgerRevisionContent|reconciliationManifest)-[0-9a-f]{64}\.json$`)
	temporaryName = regexp.MustCompile(`^\.building-[0-9]+\.tmp$`)
)

// Keys wraps the data key of one file. context names the file the wrapped key is bound to.
type Keys struct {
	Wrap   func(ctx context.Context, context string, dek []byte) (version string, wrapped []byte, err error)
	Unwrap func(ctx context.Context, context, version string, wrapped []byte) ([]byte, error)
}

var _ port.Files = (*Store)(nil)

type Store struct {
	root *os.Root
	base fs.FileInfo
	keys Keys
}

// Open uses an existing directory. A missing root is an error, not an empty store.
func Open(rootPath string, keys Keys) (*Store, error) {
	if keys.Wrap == nil {
		return nil, ErrStorage
	}

	return open(rootPath, keys)
}

func open(rootPath string, keys Keys) (*Store, error) {
	if !filepath.IsAbs(rootPath) || keys.Unwrap == nil {
		return nil, ErrStorage
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, ErrStorage
	}
	base, err := root.Stat(".")
	if err != nil {
		_ = root.Close()
		return nil, ErrStorage
	}

	return &Store{root: root, base: base, keys: keys}, nil
}

func (s *Store) Close() { _ = s.root.Close() }

// same is false once the path of the root names another directory, such as after a remount.
func (s *Store) same() bool {
	current, err := os.Stat(s.root.Name())
	return err == nil && os.SameFile(s.base, current)
}

func (s *Store) NewKey(ctx context.Context, revisionID, role string) (string, []byte, error) {
	if !validFile(revisionID, role) {
		return "", nil, ErrStorage
	}

	dek := make([]byte, keyBytes)
	defer clear(dek)
	if _, err := rand.Read(dek); err != nil {
		return "", nil, ErrStorage
	}
	version, wrapped, err := s.keys.Wrap(ctx, wrapContext+fileContext(revisionID, role), dek)
	if err != nil || version == "" || len(wrapped) != wrappedBytes {
		return "", nil, ErrStorage
	}

	return version, wrapped, nil
}

func (s *Store) Intact(ctx context.Context, file port.File) (bool, error) {
	plaintext, intact, err := s.decrypt(ctx, file)
	clear(plaintext)

	return intact, err
}

// present returns the name of the file when it exists under its final name with the size of the record.
func (s *Store) present(ctx context.Context, file port.File) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	name, err := s.name(file)
	if err != nil {
		return "", false, err
	}

	info, err := s.root.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return name, false, nil
	case err != nil || !info.Mode().IsRegular():
		return "", false, ErrStorage
	}

	return name, info.Size() == file.ByteSize+int64(overhead), nil
}

// decrypt returns the plaintext of an intact file. A missing or damaged one is not an error.
func (s *Store) decrypt(ctx context.Context, file port.File) ([]byte, bool, error) {
	name, present, err := s.present(ctx, file)
	if err != nil || !present {
		return nil, false, err
	}

	// A key that cannot be unwrapped is a configuration fault, not a damaged file.
	aead, err := s.aead(ctx, file)
	if err != nil {
		return nil, false, err
	}
	stored, err := s.read(name, file.ByteSize+int64(overhead))
	if err != nil {
		return nil, false, err
	}
	if string(stored[:len(magic)]) != magic {
		return nil, false, nil
	}
	plaintext, err := aead.Open(nil, nil, stored[len(magic):], []byte(fileContext(file.RevisionID, file.Role)))
	if err != nil {
		return nil, false, nil
	}
	if digest(plaintext) != file.SHA256 {
		clear(plaintext)
		return nil, false, nil
	}

	return plaintext, true, nil
}

func (s *Store) read(name string, size int64) ([]byte, error) {
	opened, err := s.root.Open(name)
	if err != nil {
		return nil, ErrStorage
	}
	defer opened.Close()

	content := make([]byte, size)
	if _, err := io.ReadFull(opened, content); err != nil {
		return nil, ErrStorage
	}

	return content, nil
}

func (s *Store) Stage(ctx context.Context, file port.File, plaintext []byte) (port.Staged, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	final, err := s.name(file)
	if err != nil || int64(len(plaintext)) != file.ByteSize || digest(plaintext) != file.SHA256 {
		return nil, ErrStorage
	}
	if err := s.prepareDirectory(file, final); err != nil {
		return nil, err
	}

	aead, err := s.aead(ctx, file)
	if err != nil {
		return nil, err
	}
	sealed := append(make([]byte, 0, len(plaintext)+overhead), magic...)
	sealed = aead.Seal(sealed, nil, plaintext, []byte(fileContext(file.RevisionID, file.Role)))

	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, ErrStorage
	}
	temporary := path.Join(file.RevisionID,
		".building-"+strconv.FormatUint(binary.BigEndian.Uint64(random[:]), 10)+".tmp")
	if err := s.write(temporary, sealed); err != nil {
		return nil, err
	}

	return &staged{store: s, file: file, temporary: temporary, final: final}, nil
}

// prepareDirectory makes the directory of the Revision and refuses one that holds other bytes of the role.
func (s *Store) prepareDirectory(file port.File, final string) error {
	if err := s.root.Mkdir(file.RevisionID, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return ErrStorage
	}
	info, err := s.root.Lstat(file.RevisionID)
	if err != nil || !info.IsDir() {
		return ErrStorage
	}

	return s.visit(file.RevisionID, func(entry fs.DirEntry) error {
		match := publishedName.FindStringSubmatch(entry.Name())
		if match != nil && match[1] == file.Role && path.Join(file.RevisionID, entry.Name()) != final {
			return port.ErrConflict
		}

		return nil
	})
}

func (s *Store) write(name string, content []byte) error {
	created, err := s.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return ErrStorage
	}

	_, err = created.Write(content)
	if err == nil {
		err = created.Sync()
	}
	if err = errors.Join(err, created.Close()); err != nil {
		_ = s.root.Remove(name)
		return ErrStorage
	}

	return nil
}

func (s *Store) ListUnfinished(ctx context.Context, visit func(revisionID string) error) error {
	if !s.same() {
		return ErrStorage
	}

	return s.visit(".", func(entry fs.DirEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !entry.IsDir() || !revisionName.MatchString(entry.Name()) {
			return nil
		}

		unfinished := false
		if err := s.visit(entry.Name(), func(file fs.DirEntry) error {
			unfinished = unfinished || temporaryName.MatchString(file.Name())
			return nil
		}); err != nil {
			return err
		}
		if !unfinished {
			return nil
		}

		return visit(entry.Name())
	})
}

func (s *Store) RemoveTemporaries(ctx context.Context, revisionID string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if !revisionName.MatchString(revisionID) || !s.same() {
		return 0, ErrStorage
	}

	var names []string
	if err := s.visit(revisionID, func(entry fs.DirEntry) error {
		if entry.Type().IsRegular() && temporaryName.MatchString(entry.Name()) {
			names = append(names, entry.Name())
		}
		return nil
	}); err != nil {
		return 0, err
	}

	removed := 0
	for _, name := range names {
		err := s.root.Remove(path.Join(revisionID, name))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return removed, ErrStorage
		}
		if err == nil {
			removed++
		}
	}
	// Only an empty directory goes; a directory with published files stays.
	_ = s.root.Remove(revisionID)

	return removed, nil
}

// visit reads a directory in batches. A directory that is gone has no entries.
func (s *Store) visit(name string, each func(fs.DirEntry) error) error {
	directory, err := s.root.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return ErrStorage
	}
	defer directory.Close()

	for {
		entries, err := directory.ReadDir(listBatchSize)
		for _, entry := range entries {
			if err := each(entry); err != nil {
				return err
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return ErrStorage
		}
	}
}

func (s *Store) name(file port.File) (string, error) {
	if !validFile(file.RevisionID, file.Role) || !sha256Name.MatchString(file.SHA256) || file.ByteSize <= 0 ||
		!s.same() {
		return "", ErrStorage
	}

	return path.Join(file.RevisionID, file.Role+"-"+file.SHA256+".json"), nil
}

func (s *Store) aead(ctx context.Context, file port.File) (cipher.AEAD, error) {
	dek, err := s.keys.Unwrap(ctx, wrapContext+fileContext(file.RevisionID, file.Role), file.KeyVersion,
		file.WrappedDEK)
	if err != nil {
		return nil, ErrStorage
	}
	defer clear(dek)
	if len(dek) != keyBytes {
		return nil, ErrStorage
	}

	block, err := aes.NewCipher(dek)
	if err != nil {
		return nil, ErrStorage
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, ErrStorage
	}

	return aead, nil
}

func validFile(revisionID, role string) bool {
	return revisionName.MatchString(revisionID) && (role == port.LedgerRole || role == port.ManifestRole)
}

func fileContext(revisionID, role string) string { return revisionID + ":" + role }

func digest(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

type staged struct {
	store     *Store
	file      port.File
	temporary string
	final     string
	done      bool
}

func (s *staged) Publish(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.done || !s.store.same() {
		return ErrStorage
	}

	// The rename replaces a damaged file of the same name.
	if err := s.store.root.Rename(s.temporary, s.final); err != nil {
		// A reader can hold the old name open. An intact file there needs no replacement.
		if intact, checkErr := s.store.Intact(ctx, s.file); checkErr != nil || !intact {
			return ErrStorage
		}
		s.Discard()
		return nil
	}
	s.done = true

	return nil
}

func (s *staged) Discard() {
	if s.done {
		return
	}
	s.done = true
	_ = s.store.root.Remove(s.temporary)
}
