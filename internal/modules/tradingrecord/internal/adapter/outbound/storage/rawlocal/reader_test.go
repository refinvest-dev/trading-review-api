package rawlocal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"path"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
)

// publishObject stores plaintext through the writing side and returns what a read needs.
func publishObject(t *testing.T, root string, plaintext []byte) (storage.RawReadRequest, string, func(context.Context, int64, string, []byte) ([]byte, error)) {
	t.Helper()
	wrappingKey := bytes.Repeat([]byte{9}, 32)
	wrap := func(_ context.Context, id int64, dek []byte) (string, []byte, error) {
		gcm, err := artifactGCM(wrappingKey)
		if err != nil {
			return "", nil, err
		}
		nonce := bytes.Repeat([]byte{3}, nonceSize)
		return "k1", gcm.Seal(nonce, nonce, dek, artifactAAD(id)), nil
	}
	unwrap := func(_ context.Context, id int64, _ string, wrapped []byte) ([]byte, error) {
		gcm, err := artifactGCM(wrappingKey)
		if err != nil {
			return nil, err
		}
		return gcm.Open(nil, wrapped[:nonceSize], wrapped[nonceSize:], artifactAAD(id))
	}
	store, err := Open(root, 1, wrap, unwrap, func(error) {})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	digest := sha256.Sum256(plaintext)
	content := importing.ArtifactContent{Role: importing.TradeHistoryRole, ContentType: "text/csv", DialectCandidate: "AUTO", ByteSize: int64(len(plaintext)), SHA256: hex.EncodeToString(digest[:])}
	key, err := store.Reserve(t.Context(), 101, content.Role, acceptReservation)
	if err != nil {
		t.Fatal(err)
	}
	object, err := store.Prepare(t.Context(), storage.RawCandidate{ObjectKey: key, SessionID: 101, ArtifactID: 801, Content: content}, bytes.NewReader(plaintext))
	if err != nil {
		t.Fatal(err)
	}
	return storage.RawReadRequest{ArtifactID: 801, ObjectKey: object.Key, KeyVersion: object.KeyVersion,
		WrappedDEK: object.WrappedDEK, SHA256: content.SHA256, ByteSize: content.ByteSize}, store.StorageID(), unwrap
}

func TestReaderReturnsVerifiedPlaintextAndReleasesItsSlot(t *testing.T) {
	root := t.TempDir()
	plaintext := []byte("time,quantity\n2026-01-01,1\n")
	request, storageID, unwrap := publishObject(t, root, plaintext)
	reader, err := OpenReader(root, storageID, 1, unwrap)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	if exists, err := reader.Exists(t.Context(), request.ObjectKey); err != nil || !exists {
		t.Fatal("published object not found", err)
	}
	body, err := reader.Read(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(body)
	if err != nil || !bytes.Equal(got, plaintext) {
		t.Fatal("plaintext differs", err)
	}

	// The only slot is still held until Close.
	held, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := reader.Read(held, request); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("a second body did not wait for the slot:", err)
	}
	if err := errors.Join(body.Close(), body.Close()); err != nil {
		t.Fatal(err)
	}
	if _, err := body.Read(make([]byte, 1)); err == nil {
		t.Fatal("closed body still readable")
	}
	again, err := reader.Read(t.Context(), request)
	if err != nil {
		t.Fatal("slot was not released:", err)
	}
	_ = again.Close()
}

func TestReaderRefusesObjectsThatDoNotMatchTheStoredIdentity(t *testing.T) {
	root := t.TempDir()
	request, storageID, unwrap := publishObject(t, root, []byte("time,quantity\n"))
	reader, err := OpenReader(root, storageID, 1, unwrap)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	for name, change := range map[string]func(*storage.RawReadRequest){
		"other artifact": func(r *storage.RawReadRequest) { r.ArtifactID++ },
		"other size":     func(r *storage.RawReadRequest) { r.ByteSize++ },
		"other digest":   func(r *storage.RawReadRequest) { r.SHA256 = hex.EncodeToString(make([]byte, 32)) },
		"missing object": func(r *storage.RawReadRequest) {
			r.ObjectKey = path.Join(path.Dir(r.ObjectKey), "00000000-0000-4000-8000-000000000000")
		},
		"traversal key": func(r *storage.RawReadRequest) { r.ObjectKey = "objects/../identity" },
		"empty size":    func(r *storage.RawReadRequest) { r.ByteSize = 0 },
	} {
		candidate := request
		change(&candidate)
		// Every refusal must also give the single slot back, or the next case would block.
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		if _, err := reader.Read(ctx, candidate); !errors.Is(err, importartifact.ErrStorage) {
			t.Errorf("%s: %v", name, err)
		}
		cancel()
	}

	missing := path.Join(path.Dir(request.ObjectKey), "00000000-0000-4000-8000-000000000000")
	if exists, err := reader.Exists(t.Context(), missing); err != nil || exists {
		t.Fatal("absent object reported as present", err)
	}
}
