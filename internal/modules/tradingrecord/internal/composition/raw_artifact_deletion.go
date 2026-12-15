package composition

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/artifactdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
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

	run := func(ctx context.Context, owner, revision int64, admit func(context.Context, persistence.RawArtifactDeletionStore) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			if err := lockMember(ctx, scope, owner, revision); err != nil {
				return rawArtifactAuthorityError(err)
			}

			return admit(ctx, artifactdeletion.New(pool, scope))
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

	return importing.NewRawArtifactDeletion(run), nil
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
