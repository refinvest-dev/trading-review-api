package rawlocal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path"
	"time"
)

// Use a bounded set of stable inodes. Never unlink a lock file while another process may hold it.
func (s *Store) lockPublication(ctx context.Context, key string) (*os.File, error) {
	digest := sha256.Sum256([]byte(key))
	name := path.Join(locksDir, hex.EncodeToString(digest[:1]))
	file, err := s.root.OpenFile(name, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}

	// Closing the file releases its native lock, including when the process exits.
	timer := time.NewTicker(10 * time.Millisecond)
	defer timer.Stop()
	for {
		if err := ctx.Err(); err != nil {
			_ = file.Close()
			return nil, err
		}
		locked, err := tryPublicationLock(file)
		if locked {
			return file, nil
		}
		if err != nil {
			_ = file.Close()
			return nil, err
		}

		select {
		case <-timer.C:
		case <-ctx.Done():
			_ = file.Close()
			return nil, ctx.Err()
		}
	}
}
