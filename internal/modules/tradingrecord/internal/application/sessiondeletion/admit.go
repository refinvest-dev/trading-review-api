// Package sessiondeletion decides how one ImportSession deletion command is admitted.
package sessiondeletion

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

func Bind(store persistence.SessionDeletionStore) sessiondelete.Admission {
	return sessiondelete.Admission{
		Replay: func(ctx context.Context, cmd sessiondelete.Command) (*sessiondelete.Receipt, error) {
			return replay(ctx, store, cmd)
		},
		LockTarget: func(ctx context.Context, cmd sessiondelete.Command) (sessiondelete.Target, *sessiondelete.Receipt, error) {
			return lockTarget(ctx, store, cmd)
		},
		StoreNew: func(ctx context.Context, cmd sessiondelete.Command, target sessiondelete.Target, id int64, counts sessiondelete.RelatedCounts) (sessiondelete.Receipt, error) {
			return storeNew(ctx, store, cmd, target, id, counts)
		},
	}
}

func replay(ctx context.Context, store persistence.SessionDeletionStore, cmd sessiondelete.Command) (*sessiondelete.Receipt, error) {
	if err := cmd.Validate(); err != nil {
		return nil, err
	}

	want := fingerprint(cmd.SessionID)
	claim, err := store.Claim(ctx, cmd, want)
	if err != nil {
		return nil, err
	}
	if !claim.New {
		// The key decides before any target lookup.
		if !validFingerprint(claim.Fingerprint) {
			return nil, sessiondelete.ErrIntegrity
		}
		if claim.Fingerprint != want {
			return nil, sessiondelete.ErrConflict
		}
		if claim.RequestID <= 0 {
			return nil, sessiondelete.ErrIntegrity
		}
		saved, err := load(ctx, store, cmd, claim.RequestID)
		if err != nil {
			return nil, err
		}
		return &saved.Receipt, nil
	}

	original, err := store.FindOriginal(ctx, cmd)
	if err != nil || original == 0 {
		return nil, err
	}

	return bindOriginal(ctx, store, cmd, original)
}

func lockTarget(ctx context.Context, store persistence.SessionDeletionStore, cmd sessiondelete.Command) (sessiondelete.Target, *sessiondelete.Receipt, error) {
	target, original, err := store.LockTarget(ctx, cmd)
	if err != nil {
		return sessiondelete.Target{}, nil, err
	}
	if original != 0 {
		receipt, err := bindOriginal(ctx, store, cmd, original)
		return sessiondelete.Target{}, receipt, err
	}

	return target, nil, nil
}

func bindOriginal(ctx context.Context, store persistence.SessionDeletionStore, cmd sessiondelete.Command, id int64) (*sessiondelete.Receipt, error) {
	saved, err := load(ctx, store, cmd, id)
	if err != nil {
		return nil, err
	}
	if err := store.CompleteKey(ctx, cmd, id); err != nil {
		return nil, err
	}

	return &saved.Receipt, nil
}

func storeNew(ctx context.Context, store persistence.SessionDeletionStore, cmd sessiondelete.Command, target sessiondelete.Target, id int64, counts sessiondelete.RelatedCounts) (sessiondelete.Receipt, error) {
	if err := cmd.Validate(); err != nil {
		return sessiondelete.Receipt{}, err
	}
	if id <= 0 || target.SessionID != cmd.SessionID || target.BookID <= 0 || target.AccountID <= 0 ||
		target.Generation < 0 || target.Generation == math.MaxInt64 ||
		target.Version < 0 || target.Version == math.MaxInt64 ||
		counts.AnalysisRuns < 0 || counts.ReprocessingRuns < 0 {
		return sessiondelete.Receipt{}, sessiondelete.ErrIntegrity
	}

	if err := store.StoreNew(ctx, cmd, target, id, counts); err != nil {
		return sessiondelete.Receipt{}, err
	}
	if err := store.CompleteKey(ctx, cmd, id); err != nil {
		return sessiondelete.Receipt{}, err
	}
	saved, err := load(ctx, store, cmd, id)
	if err != nil {
		return sessiondelete.Receipt{}, err
	}

	affected := saved.Affected
	if saved.State != "REQUESTED" || saved.RequestedScope != "IMPORT_SESSION_SUBTREE" ||
		saved.Generation != target.Generation+1 || affected.SnapshotStatus != "REQUEST_TIME_SNAPSHOT" ||
		affected.Accounts != 0 || affected.Books != 0 || affected.ImportSessions != 1 || affected.Artifacts > 2 ||
		affected.LedgerRevisions != int64(len(target.RevisionIDs)) ||
		affected.AnalysisRuns != counts.AnalysisRuns || affected.ReprocessingRuns != counts.ReprocessingRuns {
		return sessiondelete.Receipt{}, sessiondelete.ErrIntegrity
	}

	return saved.Receipt, nil
}

// load verifies that a retained request is the one this command may be answered with.
func load(ctx context.Context, store persistence.SessionDeletionStore, cmd sessiondelete.Command, id int64) (persistence.SessionDeletionReceipt, error) {
	saved, err := store.LoadByID(ctx, cmd.OwnerID, id)
	if errors.Is(err, sessiondelete.ErrNotFound) {
		return persistence.SessionDeletionReceipt{}, sessiondelete.ErrIntegrity
	}
	if err != nil {
		return persistence.SessionDeletionReceipt{}, err
	}
	if saved.ID != id || saved.OwnerID != cmd.OwnerID || saved.SessionID != cmd.SessionID || !validReceipt(saved) {
		return persistence.SessionDeletionReceipt{}, sessiondelete.ErrIntegrity
	}

	return saved, nil
}

// Core hashes the decimal UTF-8 byte length, a NUL, and the Session ID.
func fingerprint(sessionID int64) string {
	id := strconv.FormatInt(sessionID, 10)
	digest := sha256.Sum256([]byte(strconv.Itoa(len(id)) + "\x00" + id))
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
