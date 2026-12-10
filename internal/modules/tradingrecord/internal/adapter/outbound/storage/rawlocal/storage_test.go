package rawlocal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
)

func TestVerifyStageReadsJVMRIA1Envelope(t *testing.T) {
	// Java AES/GCM/NoPadding with ID 801 as ASCII AAD and fixed synthetic keys and nonces.
	const encoded = "5249413102020202020202020202020256848232c87663706dc4b2194b59f51ef45c6942c1f4bfb3f8de297282ad"
	const wrapped = "0101010101010101010101017dea82bc9bb4e705dadfd72a7b3c7b3aa3f01fff139c3018533a48696dbf3db036601198c9ac7058c1f47f2070e9faca"
	unwrap := func(_ context.Context, id int64, version string, encrypted []byte) ([]byte, error) {
		if version != "fixture-key" {
			return nil, errors.New("wrong fixture key")
		}
		gcm, err := artifactGCM(bytes.Repeat([]byte{7}, 32))
		if err != nil {
			return nil, err
		}
		return gcm.Open(nil, encrypted[:nonceSize], encrypted[nonceSize:], artifactAAD(id))
	}
	s := testStore(t, t.TempDir(), unwrap)
	file, err := hex.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	dek, err := hex.DecodeString(wrapped)
	if err != nil {
		t.Fatal(err)
	}
	key := path.Join(stagingDir, "jvm-fixture")
	if err := s.root.WriteFile(key, file, 0o600); err != nil {
		t.Fatal(err)
	}

	plaintext := []byte("time,quantity\n")
	digest := sha256.Sum256(plaintext)
	input := storage.RawCandidate{ArtifactID: 801, Content: importing.ArtifactContent{ByteSize: int64(len(plaintext)), SHA256: hex.EncodeToString(digest[:])}}
	object := importing.RawObject{KeyVersion: "fixture-key", WrappedDEK: dek}
	if err := s.verifyStage(t.Context(), key, input, make([]byte, len(plaintext)+tagSize), object); err != nil {
		t.Fatal(err)
	}
	input.ArtifactID++
	if err := s.verifyStage(t.Context(), key, input, make([]byte, len(plaintext)+tagSize), object); !errors.Is(err, importartifact.ErrStorage) {
		t.Fatal("ciphertext accepted with an unrelated artifact identity")
	}
}

func TestSweepDiscardedAfterReopenLeavesUndecidedObject(t *testing.T) {
	root := t.TempDir()
	s := testStore(t, root, nil)
	scope := strings.Repeat("a", 64)
	objectKey := path.Join(objectsDir, scope, "00000000-0000-4000-8000-000000000001")
	discardKey := path.Join(discardDir, scope+"-00000000-0000-4000-8000-000000000002")
	if err := ensureDirectory(s.root, path.Dir(objectKey)); err != nil {
		t.Fatal(err)
	}
	// Model restart after a confirmed discard was moved, before the unlink completed.
	for _, key := range []string{objectKey, discardKey} {
		if err := s.root.WriteFile(key, []byte("ciphertext"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	reopened := testStore(t, root, nil)
	removed, err := reopened.SweepDiscarded(t.Context(), 1)
	if err != nil || removed != 1 {
		t.Fatalf("sweep removed %d: %v", removed, err)
	}
	if _, err := reopened.root.Stat(discardKey); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("confirmed discard still exists")
	}
	if _, err := reopened.root.Stat(objectKey); err != nil {
		t.Fatal("unresolved Object was deleted")
	}
	if err := reopened.Discard(t.Context(), "../"+objectKey); !errors.Is(err, importartifact.ErrUploadCleanup) {
		t.Fatal("incorrect Object key accepted")
	}
}

func TestDiscardPreventsLaterLinkAndRemovesAlreadyLinkedObject(t *testing.T) {
	s := testStore(t, t.TempDir(), nil)
	for _, published := range []bool{false, true} {
		key, err := s.Reserve(t.Context(), 1, "TRADE_HISTORY", acceptReservation)
		if err != nil {
			t.Fatal(err)
		}
		if err := ensureDirectory(s.root, path.Dir(key)); err != nil {
			t.Fatal(err)
		}
		stage := path.Join(stagingDir, path.Base(path.Dir(key))+"-"+path.Base(key))
		if err := s.writeStage(stage, [headerSize]byte{}, []byte("ciphertext")); err != nil {
			t.Fatal(err)
		}
		if published {
			if err := s.root.Link(stage, key); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.Discard(t.Context(), key); err != nil {
			t.Fatal(err)
		}
		if err := s.root.Link(stage, key); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("late link from a discarded stage was not fenced: %v", err)
		}
		if _, err := s.root.Stat(key); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("discarded Object exists: %v", err)
		}
	}
}

func TestPublicationLockExcludesDiscardAcrossHandles(t *testing.T) {
	root := t.TempDir()
	writer := testStore(t, root, nil)
	recovery := testStore(t, root, nil)
	key, err := writer.Reserve(t.Context(), 1, "TRADE_HISTORY", acceptReservation)
	if err != nil {
		t.Fatal(err)
	}
	publication, err := writer.lockPublication(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	defer publication.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := recovery.Discard(ctx, key); !errors.Is(err, importartifact.ErrUploadCleanup) || ctx.Err() == nil {
		t.Fatalf("recovery passed the live publication lock: %v", err)
	}
	stage := path.Join(stagingDir, path.Base(path.Dir(key))+"-"+path.Base(key))
	if _, err := writer.root.Stat(stage); err != nil {
		t.Fatal("staging was removed under a live publication lock:", err)
	}
	if err := publication.Close(); err != nil {
		t.Fatal(err)
	}
	if err := recovery.Discard(t.Context(), key); err != nil {
		t.Fatal("recovery could not take released publication lock:", err)
	}
}

func TestReservationCreatesNoFileUntilJournalAccepts(t *testing.T) {
	s := testStore(t, t.TempDir(), nil)
	key, err := s.Reserve(t.Context(), 1, "TRADE_HISTORY", func(ctx context.Context, key string) error {
		scope, id, ok := objectParts(key)
		if !ok {
			t.Fatal("journal received an invalid key")
		}
		if _, err := s.root.Lstat(path.Join(stagingDir, scope+"-"+id)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("an unjournaled staging inode was created:", err)
		}
		// Even before the callback returns, another handle cannot discard this key.
		wait, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
		if err := s.Discard(wait, key); !errors.Is(err, importartifact.ErrUploadCleanup) || wait.Err() == nil {
			t.Fatalf("discard overtook the journal decision: %v", err)
		}
		return importartifact.ErrDeleted
	})
	if key != "" || !errors.Is(err, importartifact.ErrDeleted) {
		t.Fatalf("rejected reservation returned %q, %v", key, err)
	}
	entries, err := fs.ReadDir(s.root.FS(), stagingDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("rejected reservation left staged files: %d, %v", len(entries), err)
	}
}

func acceptReservation(context.Context, string) error { return nil }

func TestReadVerifiedPayloadChecksLimitHashAndTerminalError(t *testing.T) {
	data := make([]byte, importing.MaxRawArtifactBytes)
	reader := &countedSource{left: len(data) + 8}
	err := readVerifiedPayload(t.Context(), reader, data, "")
	if !errors.Is(err, importartifact.ErrTooLarge) || reader.read != len(data)+1 || reader.max > 64*1024 {
		t.Fatalf("oversize source read beyond its budget: read=%d, max chunk=%d, err=%v", reader.read, reader.max, err)
	}
	if err := readVerifiedPayload(t.Context(), strings.NewReader("abcd"), data[:4], strings.Repeat("a", 64)); !errors.Is(err, importartifact.ErrChecksum) {
		t.Fatalf("accepted incorrect checksum: %v", err)
	}
	if err := readVerifiedPayload(t.Context(), &countedSource{left: 4, fail: true}, data[:4], ""); !errors.Is(err, importartifact.ErrUploadRead) {
		t.Fatalf("accepted transport failure with all declared bytes present: %v", err)
	}
}

type countedSource struct {
	left, read, max int
	fail            bool
}

func (r *countedSource) Read(p []byte) (int, error) {
	r.max = max(r.max, len(p))
	if r.left == 0 {
		return 0, io.EOF
	}
	n := min(r.left, len(p))
	r.left -= n
	r.read += n
	if r.fail && r.left == 0 {
		return n, io.ErrUnexpectedEOF
	}
	return n, nil
}

func testStore(t *testing.T, root string, unwrap func(context.Context, int64, string, []byte) ([]byte, error)) *Store {
	t.Helper()
	if unwrap == nil {
		unwrap = func(context.Context, int64, string, []byte) ([]byte, error) {
			return nil, errors.New("unused fixture key")
		}
	}
	s, err := Open(root, 1, func(context.Context, int64, []byte) (string, []byte, error) {
		return "", nil, errors.New("unused fixture key")
	}, unwrap, func(err error) { t.Error(err) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}
