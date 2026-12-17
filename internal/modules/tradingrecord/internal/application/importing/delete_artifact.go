package importing

import (
	"context"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

type RawArtifactDeletionTx func(context.Context, int64, int64, func(context.Context, persistence.RawArtifactDeletionStore) error) error

func NewRawArtifactDeletion(run RawArtifactDeletionTx) artifactdelete.Execute {
	return func(ctx context.Context, cmd artifactdelete.Command, revision, requestID int64) (artifactdelete.Receipt, error) {
		if err := cmd.Validate(); err != nil {
			return artifactdelete.Receipt{}, err
		}
		if revision <= 0 {
			return artifactdelete.Receipt{}, artifactdelete.ErrAuthorityUnavailable
		}
		if requestID < 0 {
			return artifactdelete.Receipt{}, artifactdelete.ErrInvalidArgument
		}

		var result artifactdelete.Receipt
		err := run(ctx, cmd.OwnerID, revision, func(ctx context.Context, store persistence.RawArtifactDeletionStore) error {
			var err error
			result, err = admitRawArtifactDeletion(ctx, store, cmd, requestID)
			return err
		})
		if err != nil {
			return artifactdelete.Receipt{}, err
		}

		return result, nil
	}
}

// WithPreparedRequestID checks replay and the live target first, with no ID.
// Only a new request prepares an ID outside the Tx; the second call repeats the
// Member, key and scope checks before anything is written.
func WithPreparedRequestID(
	execute artifactdelete.Execute, nextID func(context.Context) (int64, error),
) artifactdelete.ExecuteAuthorized {
	return func(ctx context.Context, cmd artifactdelete.Command, revision int64) (artifactdelete.Receipt, error) {
		receipt, err := execute(ctx, cmd, revision, 0)
		if !errors.Is(err, artifactdelete.ErrIDRequired) {
			return receipt, err
		}

		id, err := nextID(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return artifactdelete.Receipt{}, err
			}
			return artifactdelete.Receipt{}, artifactdelete.ErrUnavailable
		}
		if id <= 0 {
			return artifactdelete.Receipt{}, artifactdelete.ErrIntegrity
		}

		return execute(ctx, cmd, revision, id)
	}
}

func admitRawArtifactDeletion(ctx context.Context, store persistence.RawArtifactDeletionStore, cmd artifactdelete.Command, requestID int64) (artifactdelete.Receipt, error) {
	fingerprint := framedFingerprint(strconv.FormatInt(cmd.ArtifactID, 10))
	claim, err := store.Claim(ctx, cmd, fingerprint)
	if err != nil {
		return artifactdelete.Receipt{}, err
	}
	if !claim.New {
		decoded, err := hex.DecodeString(claim.Fingerprint)
		if err != nil || len(decoded) != 32 || strings.ToLower(claim.Fingerprint) != claim.Fingerprint || claim.RequestID <= 0 {
			return artifactdelete.Receipt{}, artifactdelete.ErrIntegrity
		}
		if claim.Fingerprint != fingerprint {
			return artifactdelete.Receipt{}, artifactdelete.ErrConflict
		}
		return store.LoadReceipt(ctx, cmd, claim.RequestID)
	}

	target, existing, err := store.Resolve(ctx, cmd)
	if err != nil {
		return artifactdelete.Receipt{}, err
	}
	if existing != nil {
		if err := store.CompleteKey(ctx, cmd, existing.ID); err != nil {
			return artifactdelete.Receipt{}, err
		}
		return *existing, nil
	}
	if requestID == 0 {
		return artifactdelete.Receipt{}, artifactdelete.ErrIDRequired
	}

	if err := store.StoreNew(ctx, cmd, target, requestID); err != nil {
		return artifactdelete.Receipt{}, err
	}
	if err := store.CompleteKey(ctx, cmd, requestID); err != nil {
		return artifactdelete.Receipt{}, err
	}

	return store.LoadReceipt(ctx, cmd, requestID)
}
