package workspace

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/revisionfiles"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
)

var _ storage.ResultSpools = (*Workspaces)(nil)

// Create opens one spool file in the Run workspace. It holds the workspace's shared lock until Close, so a
// deletion of the Run waits for it, and refuses a Run whose deletion already started.
func (w *Workspaces) Create(ctx context.Context, runID string) (storage.ResultSpool, error) {
	if ctx.Err() != nil || !canonicalUUID.MatchString(runID) || !w.sameLayout() {
		return nil, storage.ErrResultSpool
	}
	key := scopeKey("RUN:" + runID)
	control, err := w.openLock(filepath.Join("control", key+".lock"))
	if err != nil {
		return nil, storage.ErrResultSpool
	}
	unlock, err := trySharedLock(control)
	if err != nil || unlock == nil {
		_ = control.Close()
		return nil, storage.ErrResultSpool
	}
	spool := &resultSpool{workspaces: w, control: control, unlock: unlock}
	if err := spool.open(key); err != nil {
		_ = spool.Close()
		return nil, storage.ErrResultSpool
	}
	return spool, nil
}

// CreateRevisionSpool opens one spool file in the Revision workspace, for a copy derived from the Revision. The
// spool takes over the lock of the lease, and its name is one that Sweep recognizes.
func (w *Workspaces) CreateRevisionSpool(ctx context.Context, revisionID string) (revisionfiles.Spool, error) {
	lease, err := w.leaseRevision(ctx, revisionID)
	if err != nil {
		return nil, err
	}
	spool := &resultSpool{workspaces: w, control: lease.control, unlock: lease.unlock}
	if err := spool.open(lease.key); err != nil {
		_ = spool.Close()
		return nil, revisionfiles.ErrUnavailable
	}

	return spool, nil
}

type resultSpool struct {
	workspaces *Workspaces
	control    *os.File
	unlock     func()
	file       *os.File
	name       string
	block      cipher.Block
	iv         [aes.BlockSize]byte
	writer     cipher.Stream
}

func (s *resultSpool) open(key string) error {
	root := s.workspaces.root
	if _, err := root.Lstat(filepath.Join("control", key+".deleted")); !errors.Is(err, fs.ErrNotExist) {
		return storage.ErrResultSpool
	}
	directory := filepath.Join("data", key)
	if err := root.Mkdir(directory, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if info, err := root.Lstat(directory); err != nil || !info.IsDir() {
		return storage.ErrResultSpool
	}

	var random [32 + 16 + aes.BlockSize]byte
	defer clear(random[:])
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	block, err := aes.NewCipher(random[:32])
	if err != nil {
		return err
	}
	copy(s.iv[:], random[48:])
	s.block, s.writer = block, cipher.NewCTR(block, s.iv[:])

	s.name = filepath.Join(directory, "payload-"+hex.EncodeToString(random[32:48])+".spool")
	s.file, err = root.OpenFile(s.name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	return err
}

func (s *resultSpool) Write(plain []byte) (int, error) {
	if s.file == nil {
		return 0, storage.ErrResultSpool
	}
	// The key stream advances with every byte, so a failed write ends the spool.
	sealed := make([]byte, len(plain))
	s.writer.XORKeyStream(sealed, plain)
	n, err := s.file.Write(sealed)
	if err != nil {
		_ = s.file.Close()
		s.file = nil
	}
	return n, err
}

// Reader trusts nothing it reads back: the caller checks the hash of the plain bytes again.
func (s *resultSpool) Reader() (io.ReadCloser, error) {
	if s.file == nil {
		return nil, storage.ErrResultSpool
	}
	file, err := s.workspaces.root.Open(s.name)
	if err != nil {
		return nil, storage.ErrResultSpool
	}
	return struct {
		io.Reader
		io.Closer
	}{cipher.StreamReader{S: cipher.NewCTR(s.block, s.iv[:]), R: file}, file}, nil
}

func (s *resultSpool) Close() error {
	if s.control == nil {
		return nil
	}
	var err error
	if s.file != nil {
		err = s.file.Close()
		s.file = nil
	}
	if s.name != "" {
		if removeErr := s.workspaces.root.Remove(s.name); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
		// Fails harmlessly while another copy of the Run is open.
		_ = s.workspaces.root.Remove(filepath.Dir(s.name))
	}
	s.unlock()
	err = errors.Join(err, s.control.Close())
	s.control, s.block, s.writer = nil, nil, nil
	if err != nil {
		return storage.ErrResultSpool
	}
	return nil
}
