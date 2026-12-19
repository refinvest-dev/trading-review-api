package bootstrap

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

// NewSessionDeletionAdmission composes the in-process capability. Main and HTTP
// do not mount it. LockMember must recheck the ImportSession DELETE authority
// revision and hold its Member lock in the supplied Tx.
func NewSessionDeletionAdmission(
	pool *pgxpool.Pool,
	runner *database.Runner,
	lockMember func(context.Context, *database.Scope, int64, int64) error,
	nextID func(context.Context) (int64, error),
) (sessiondelete.ExecuteAuthorized, error) {
	if pool == nil || runner == nil || lockMember == nil || nextID == nil {
		return nil, sessiondelete.ErrUnavailable
	}

	records, err := tradingrecord.New(pool)
	if err != nil {
		return nil, sessiondelete.ErrUnavailable
	}
	analyses, err := analysis.New(pool)
	if err != nil {
		return nil, sessiondelete.ErrUnavailable
	}

	withTx := func(ctx context.Context, fn func(context.Context, deletion.SessionParticipants) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, deletion.SessionParticipants{
				LockMemberAuthority: func(ctx context.Context, owner, revision int64) error {
					return sessionAuthorityError(lockMember(ctx, scope, owner, revision))
				},
				Record:              records.BindSessionDeletion(scope),
				CaptureReprocessing: records.BindReprocessingSessionInventory(scope),
				CaptureAnalysis:     analyses.BindSessionInventory(scope),
			})
		})
		return sessionDeletionError(err)
	}

	return func(ctx context.Context, cmd sessiondelete.Command, revision int64) (sessiondelete.Receipt, error) {
		return deletion.AdmitAuthorizedSession(ctx, withTx, nextID, cmd, revision)
	}, nil
}

func sessionAuthorityError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, sessiondelete.ErrAuthorityDenied):
		return sessiondelete.ErrAuthorityDenied
	default:
		return sessiondelete.ErrAuthorityUnavailable
	}
}

func sessionDeletionError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, database.ErrCommitUnknown) {
		return errors.Join(sessiondelete.ErrOutcomeUnknown, database.ErrCommitUnknown)
	}
	var server *pgconn.PgError
	if errors.As(err, &server) && (server.Code == "40001" || server.Code == "40P01") {
		return sessiondelete.ErrConcurrent
	}
	for _, kind := range []error{
		context.Canceled, context.DeadlineExceeded,
		sessiondelete.ErrInvalidArgument, sessiondelete.ErrInvalidKey, sessiondelete.ErrIDRequired,
		sessiondelete.ErrNotFound, sessiondelete.ErrDeleted, sessiondelete.ErrConflict,
		sessiondelete.ErrConcurrent, sessiondelete.ErrIntegrity, sessiondelete.ErrUnavailable,
		sessiondelete.ErrAuthorityDenied, sessiondelete.ErrAuthorityUnavailable,
	} {
		if errors.Is(err, kind) {
			return kind
		}
	}

	return sessiondelete.ErrUnavailable
}
