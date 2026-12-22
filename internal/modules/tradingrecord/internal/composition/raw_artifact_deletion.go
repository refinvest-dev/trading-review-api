package composition

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/artifactdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/artifactdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func NewRawArtifactDeletion(
	pool *pgxpool.Pool,
	runner *database.Runner,
	lockMember func(context.Context, *database.Scope, int64, int64) error,
) (artifactdelete.Execute, error) {
	if pool == nil || runner == nil || lockMember == nil {
		return nil, artifactdelete.ErrUnavailable
	}

	run := func(ctx context.Context, owner, revision int64, admit func(context.Context, deletion.RawArtifactDeletionStore) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			if err := lockMember(ctx, scope, owner, revision); err != nil {
				return rawArtifactAuthorityError(err)
			}

			return admit(ctx, store.New(pool, scope))
		})
		if errors.Is(err, database.ErrCommitUnknown) {
			return errors.Join(artifactdelete.ErrOutcomeUnknown, database.ErrCommitUnknown)
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && (pgErr.Code == "40001" || pgErr.Code == "40P01") {
			return artifactdelete.ErrConcurrent
		}

		return err
	}

	return artifactdeletion.NewRawArtifactDeletion(run), nil
}

// NewRawArtifactDeletionAuthorized prepares the HTTP-facing admission. The
// request ID is allocated only after replay and the live target are checked.
func NewRawArtifactDeletionAuthorized(
	pool *pgxpool.Pool, runner *database.Runner, nextID func(context.Context) (int64, error),
) (artifactdelete.ExecuteAuthorized, error) {
	if nextID == nil {
		return nil, artifactdelete.ErrUnavailable
	}
	execute, err := NewRawArtifactDeletion(pool, runner,
		func(ctx context.Context, scope *database.Scope, owner, revision int64) error {
			return LockRawArtifactDeletionMember(ctx, pool, scope, owner, revision)
		})
	if err != nil {
		return nil, err
	}

	return artifactdeletion.WithPreparedRequestID(execute, nextID), nil
}

func LockRawArtifactDeletionMember(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, owner, revision int64) error {
	return store.LockMember(ctx, pool, scope, owner, revision)
}

func rawArtifactAuthorityError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, artifactdelete.ErrAuthorityDenied):
		return artifactdelete.ErrAuthorityDenied
	default:
		return artifactdelete.ErrAuthorityUnavailable
	}
}
