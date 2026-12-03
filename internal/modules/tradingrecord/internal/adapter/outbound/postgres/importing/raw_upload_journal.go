package importing

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type RawUploadJournal struct {
	pool      *pgxpool.Pool
	runner    *database.Runner
	storageID string
	ttl       time.Duration
}

func NewRawUploadJournal(pool *pgxpool.Pool, runner *database.Runner, storageID string, ttl time.Duration) RawUploadJournal {
	return RawUploadJournal{pool: pool, runner: runner, storageID: storageID, ttl: ttl}
}

func (j RawUploadJournal) Reserve(ctx context.Context, candidate persistence.RawUploadCandidate) error {
	return j.run(ctx, func(ctx context.Context, scope *database.Scope) error {
		session := candidate.Session
		_, err := scope.Exec(ctx, j.pool, `
INSERT INTO trading_raw_upload_candidates (storage_id,object_key,artifact_id,owner_member_id,trading_book_id,
    import_session_id,session_generation,expires_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,statement_timestamp() + $8::bigint * interval '1 microsecond')`,
			j.storageID, candidate.ObjectKey, candidate.ArtifactID, int64(session.Owner), int64(session.BookID),
			int64(session.ID), session.Generation, j.ttl.Microseconds())
		return journalError(err)
	})
}

func (j RawUploadJournal) ListDue(ctx context.Context, limit int) ([]string, error) {
	var keys []string
	err := j.run(ctx, func(ctx context.Context, scope *database.Scope) error {
		return journalError(scope.Scan(ctx, j.pool, `
SELECT ARRAY(SELECT object_key FROM trading_raw_upload_candidates
    WHERE storage_id=$1 AND expires_at<=statement_timestamp()
    ORDER BY expires_at, object_key LIMIT $2)`, []any{j.storageID, limit}, &keys))
	})
	if err != nil {
		return nil, err
	}
	return keys, nil
}

func (j RawUploadJournal) MarkDiscard(ctx context.Context, key string, onlyDue bool) (bool, error) {
	var marked bool
	err := j.run(ctx, func(ctx context.Context, scope *database.Scope) error {
		var due bool
		err := scope.Scan(ctx, j.pool, `
SELECT expires_at<=clock_timestamp() FROM trading_raw_upload_candidates
WHERE storage_id=$1 AND object_key=$2 FOR UPDATE`, []any{j.storageID, key}, &due)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return safe(err)
		}
		if onlyDue && !due {
			return nil
		}

		// A statement after locking observes the result of an earlier adopter.
		id, err := j.referencedArtifact(ctx, scope, key)
		if err != nil {
			return err
		}
		if id != 0 {
			return importartifact.ErrIntegrity
		}
		if err := j.setDiscard(ctx, scope, key); err != nil {
			return err
		}
		marked = true
		return nil
	})
	return err == nil && marked, err
}

func (j RawUploadJournal) CompleteDiscard(ctx context.Context, key string) (bool, error) {
	var count int64
	err := j.run(ctx, func(ctx context.Context, scope *database.Scope) error {
		var err error
		count, err = scope.Exec(ctx, j.pool, `
DELETE FROM trading_raw_upload_candidates WHERE storage_id=$1 AND object_key=$2 AND discard`, j.storageID, key)
		return journalError(err)
	})
	return err == nil && count == 1, err
}

func (j RawUploadJournal) LockForRegistration(ctx context.Context, scope *database.Scope, object importartifact.VerifiedObject) error {
	var live bool
	err := scope.Scan(ctx, j.pool, `
SELECT NOT discard AND expires_at>clock_timestamp()
FROM trading_raw_upload_candidates
WHERE storage_id=$1 AND object_key=$2 AND artifact_id=$3 AND owner_member_id=$4::text::bigint
  AND trading_book_id=$5::text::bigint AND import_session_id=$6::text::bigint AND session_generation=$7
FOR UPDATE`, []any{j.storageID, object.ObjectKey, object.ArtifactID, object.OwnerID, object.BookID,
		object.SessionID, object.SessionGeneration}, &live)
	if errors.Is(err, pgx.ErrNoRows) {
		return importartifact.ErrCandidateClosed
	}
	if err != nil {
		return safe(err)
	}
	if !live {
		return importartifact.ErrCandidateClosed
	}
	return nil
}

// FinishRegistration runs under the candidate row lock and uses the actual Object reference.
func (j RawUploadJournal) FinishRegistration(ctx context.Context, scope *database.Scope, object importartifact.VerifiedObject) error {
	id, err := j.referencedArtifact(ctx, scope, object.ObjectKey)
	if err != nil {
		return err
	}
	if id == 0 {
		return j.setDiscard(ctx, scope, object.ObjectKey)
	}
	if id != object.ArtifactID {
		return importartifact.ErrIntegrity
	}

	count, err := scope.Exec(ctx, j.pool, `
DELETE FROM trading_raw_upload_candidates WHERE storage_id=$1 AND object_key=$2 AND NOT discard`, j.storageID, object.ObjectKey)
	if err != nil {
		return safe(err)
	}
	if count != 1 {
		return importartifact.ErrIntegrity
	}
	return nil
}

func (j RawUploadJournal) referencedArtifact(ctx context.Context, scope *database.Scope, key string) (int64, error) {
	var id int64
	err := scope.Scan(ctx, j.pool, `
SELECT id FROM trading_source_artifacts WHERE object_key=$1`, []any{key}, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, safe(err)
	}
	if id <= 0 {
		return 0, importartifact.ErrIntegrity
	}
	return id, nil
}

func (j RawUploadJournal) setDiscard(ctx context.Context, scope *database.Scope, key string) error {
	count, err := scope.Exec(ctx, j.pool, `
UPDATE trading_raw_upload_candidates SET discard=true, expires_at=LEAST(expires_at,statement_timestamp())
WHERE storage_id=$1 AND object_key=$2`, j.storageID, key)
	if err != nil {
		return safe(err)
	}
	if count != 1 {
		return importartifact.ErrIntegrity
	}
	return nil
}

func (j RawUploadJournal) run(ctx context.Context, fn func(context.Context, *database.Scope) error) error {
	var decisionErr error
	err := j.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
		if decisionErr = New(j.pool, scope).check(ctx); decisionErr != nil {
			return decisionErr
		}
		decisionErr = fn(ctx, scope)
		return decisionErr
	})
	switch {
	case err == nil:
		return nil
	case errors.Is(err, database.ErrRollbackCleanup):
		return importartifact.ErrUnavailable
	case decisionErr != nil:
		return decisionErr
	case ctx.Err() != nil:
		return ctx.Err()
	default:
		return importartifact.ErrUnavailable
	}
}

func journalError(err error) error {
	if err == nil {
		return nil
	}
	return safe(err)
}
