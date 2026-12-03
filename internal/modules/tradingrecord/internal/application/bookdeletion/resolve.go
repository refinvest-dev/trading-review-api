package bookdeletion

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

func Bind(store persistence.BookDeletionStore) bookdelete.Admission {
	findReplay := func(ctx context.Context, cmd bookdelete.Command) (*bookdelete.Receipt, error) {
		owner, ownerOK := canonicalID(cmd.OwnerID)
		bookID, bookOK := canonicalID(cmd.BookID)
		if !ownerOK || !bookOK {
			return nil, bookdelete.ErrInvalidArgument
		}
		if !idempotency.ValidKey(cmd.Key) {
			return nil, bookdelete.ErrInvalidKey
		}

		mapping, err := store.LockExistingKey(ctx, account.OwnerID(owner), cmd.Key)
		if err != nil || mapping == nil {
			return nil, err
		}

		return replay(ctx, store, account.OwnerID(owner), bookID, cmd.BookID, *mapping)
	}
	lockTarget := func(ctx context.Context, ownerID, targetID string) (bookdelete.Target, error) {
		owner, ownerOK := canonicalID(ownerID)
		bookID, bookOK := canonicalID(targetID)
		if !ownerOK || !bookOK {
			return bookdelete.Target{}, bookdelete.ErrInvalidArgument
		}

		return store.LockTarget(ctx, account.OwnerID(owner), book.ID(bookID))
	}

	return bookdelete.Admission{
		LockMemberAuthority: func(ctx context.Context, ownerID string, revision int64) error {
			owner, ok := canonicalID(ownerID)
			if !ok || revision <= 0 {
				return bookdelete.ErrAuthorityUnavailable
			}

			return store.LockMemberAuthority(ctx, account.OwnerID(owner), revision)
		},
		LockKey: func(ctx context.Context, cmd bookdelete.Command) error {
			if err := cmd.Validate(); err != nil {
				return err
			}
			owner, _ := canonicalID(cmd.OwnerID)

			return store.LockKey(ctx, account.OwnerID(owner), cmd.Key)
		},
		Replay:     findReplay,
		LockTarget: lockTarget,
		StoreNew: func(ctx context.Context, cmd bookdelete.Command, target bookdelete.Target, id int64, counts bookdelete.RelatedCounts) (bookdelete.Receipt, error) {
			return storeNew(ctx, store, cmd, target, id, counts)
		},
	}
}

func replay(ctx context.Context, store persistence.BookDeletionStore, owner account.OwnerID, bookID int64, canonicalBookID string, mapping persistence.BookDeletionMapping) (*bookdelete.Receipt, error) {
	if mapping.RequestID <= 0 || !validFingerprint(mapping.Fingerprint) {
		return nil, bookdelete.ErrIntegrity
	}
	if mapping.Fingerprint != fingerprint(canonicalBookID) {
		return nil, bookdelete.ErrConflict
	}

	record, err := store.LoadByID(ctx, owner, mapping.RequestID)
	if errors.Is(err, bookdelete.ErrNotFound) {
		return nil, bookdelete.ErrIntegrity
	}
	if err != nil {
		return nil, err
	}
	if record.ID != mapping.RequestID || record.Owner != owner || record.BookID != bookID || !validReceipt(record) {
		return nil, bookdelete.ErrIntegrity
	}

	return &record.Receipt, nil
}

func canonicalID(value string) (int64, bool) {
	id, err := strconv.ParseInt(value, 10, 64)
	return id, err == nil && id > 0 && strconv.FormatInt(id, 10) == value
}

// Core hashes the decimal UTF-8 byte length, a NUL, and the Book ID for deleteTradingBook.
func fingerprint(bookID string) string {
	digest := sha256.Sum256([]byte(strconv.Itoa(len(bookID)) + "\x00" + bookID))
	return hex.EncodeToString(digest[:])
}

func validFingerprint(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}

	for _, ch := range []byte(value) {
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return false
		}
	}

	return true
}
