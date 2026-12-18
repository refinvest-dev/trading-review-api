package normalization

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

var _ persistence.AcknowledgementStore = (*Acknowledgements)(nil)

// Acknowledgements claims and settles the ACK outbox. Every statement is its own transaction.
type Acknowledgements struct{ pool *pgxpool.Pool }

func NewAcknowledgements(pool *pgxpool.Pool) *Acknowledgements { return &Acknowledgements{pool: pool} }

func (a *Acknowledgements) Claim(ctx context.Context, owner string, now, until time.Time) (
	persistence.Acknowledgement, bool, error,
) {
	var ack persistence.Acknowledgement
	err := a.pool.QueryRow(ctx, `
WITH due AS (SELECT id FROM trading_normalization_ack_dispatches
  WHERE status='PENDING' AND next_attempt_at<=$1 AND (lease_expires_at IS NULL OR lease_expires_at<=$1)
  ORDER BY next_attempt_at,id LIMIT 1 FOR UPDATE SKIP LOCKED)
UPDATE trading_normalization_ack_dispatches a
SET lease_owner=$2::uuid,lease_expires_at=$3,attempt_count=a.attempt_count+1,updated_at=$1
FROM due WHERE a.id=due.id
RETURNING a.idempotency_key,a.core_import_session_id,a.compute_job_id,a.payload_id,a.payload_sha256,a.result_hash,
  a.attempt_token::text,a.deletion_generation,COALESCE(a.current_deletion_generation,0),a.disposition,
  a.retry_policy_json::text,a.payload_expires_at,a.created_at,a.attempt_count`, now, owner, until,
	).Scan(&ack.Key, &ack.SessionID, &ack.JobID, &ack.PayloadID, &ack.PayloadSHA256, &ack.ResultHash,
		&ack.AttemptToken, &ack.Generation, &ack.CurrentGeneration, &ack.Disposition,
		&ack.RetryPolicyJSON, &ack.PayloadExpiresAt, &ack.CreatedAt, &ack.AttemptCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return persistence.Acknowledgement{}, false, nil
	}
	if err != nil {
		return persistence.Acknowledgement{}, false, err
	}
	ack.LeaseOwner = owner
	return ack, true, nil
}

func (a *Acknowledgements) Complete(ctx context.Context, ack persistence.Acknowledgement, now time.Time) (bool, error) {
	return a.change(ctx, ack, now, `status='ACKNOWLEDGED',last_failure_code=NULL`)
}

func (a *Acknowledgements) Retry(ctx context.Context, ack persistence.Acknowledgement, code string,
	next, now time.Time,
) (bool, error) {
	return a.change(ctx, ack, now, `next_attempt_at=$4,last_failure_code=$5`, next, code)
}

func (a *Acknowledgements) Fail(ctx context.Context, ack persistence.Acknowledgement, code string,
	now time.Time,
) (bool, error) {
	return a.change(ctx, ack, now, `status='TERMINAL_FAILURE',last_failure_code=$4`, code)
}

func (a *Acknowledgements) change(ctx context.Context, ack persistence.Acknowledgement, now time.Time,
	set string, args ...any,
) (bool, error) {
	tag, err := a.pool.Exec(ctx, `UPDATE trading_normalization_ack_dispatches
SET lease_owner=NULL,lease_expires_at=NULL,updated_at=$3,`+set+`
WHERE idempotency_key=$1 AND lease_owner=$2::uuid AND lease_expires_at>$3 AND status='PENDING'`,
		append([]any{ack.Key, ack.LeaseOwner, now}, args...)...)
	return tag.RowsAffected() == 1, err
}
