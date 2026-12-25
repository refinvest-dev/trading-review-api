package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	result "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/port"
)

var _ port.Acknowledgements = (*Acknowledgements)(nil)

func (s *Store) AddAcknowledgement(ctx context.Context, ack result.Acknowledgement, at time.Time) error {
	return s.one(ctx, `
INSERT INTO trading_analysis_result_acks (run_id,attempt_token,job_id,disposition,ack_key,body_json,
  payload_expires_at,status,next_attempt_at,created_at,updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,'PENDING',$8,$8,$8)`,
		ack.RunID, ack.AttemptToken, ack.JobID, ack.Disposition, ack.Key, ack.Body, ack.ExpiresAt, at)
}

// Acknowledgements delivers outside any caller transaction.
type Acknowledgements struct{ pool *pgxpool.Pool }

func NewAcknowledgements(pool *pgxpool.Pool) *Acknowledgements { return &Acknowledgements{pool: pool} }

func (a *Acknowledgements) Claim(ctx context.Context, nonce string, lease time.Duration) (port.Delivery, bool, error) {
	d := port.Delivery{Nonce: nonce}
	err := a.pool.QueryRow(ctx, `
WITH due AS (
  SELECT run_id,attempt_token FROM trading_analysis_result_acks
  WHERE status='PENDING' AND next_attempt_at<=clock_timestamp()
    AND (lease_until IS NULL OR lease_until<=clock_timestamp())
  ORDER BY next_attempt_at,run_id
  FOR UPDATE SKIP LOCKED LIMIT 1
)
UPDATE trading_analysis_result_acks a
SET claim_epoch=a.claim_epoch+1,lease_nonce=$1::uuid,lease_until=clock_timestamp()+make_interval(secs=>$2),
  updated_at=clock_timestamp()
FROM due WHERE a.run_id=due.run_id AND a.attempt_token=due.attempt_token
RETURNING a.run_id,a.attempt_token,a.claim_epoch,a.job_id,a.ack_key,a.body_json,a.payload_expires_at,a.failures`,
		nonce, lease.Seconds()).Scan(&d.RunID, &d.AttemptToken, &d.Epoch, &d.JobID, &d.Key, &d.Body, &d.ExpiresAt,
		&d.Failures)
	if errors.Is(err, pgx.ErrNoRows) {
		return port.Delivery{}, false, nil
	}

	return d, err == nil, err
}

func (a *Acknowledgements) Now(ctx context.Context) (time.Time, error) {
	var now time.Time
	err := a.pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now)

	return now, err
}

func (a *Acknowledgements) End(ctx context.Context, d port.Delivery, status, code string) (bool, error) {
	return a.settle(ctx, d, `status=$5,last_failure_code=$6`, status, text(code))
}

func (a *Acknowledgements) Retry(ctx context.Context, d port.Delivery, code string, delay time.Duration) (
	bool, error,
) {
	return a.settle(ctx, d, `failures=failures+1,next_attempt_at=clock_timestamp()+make_interval(secs=>$5),
  last_failure_code=$6`, delay.Seconds(), text(code))
}

// settle ends the lease of the claim. An expired lease that nobody took over still settles: what Compute answered
// stays true.
func (a *Acknowledgements) settle(ctx context.Context, d port.Delivery, set string, values ...any) (bool, error) {
	tag, err := a.pool.Exec(ctx, `
UPDATE trading_analysis_result_acks SET lease_nonce=NULL,lease_until=NULL,updated_at=clock_timestamp(),`+set+`
WHERE run_id=$1 AND attempt_token=$2 AND claim_epoch=$3 AND lease_nonce=$4::uuid AND status='PENDING'`,
		append([]any{d.RunID, d.AttemptToken, d.Epoch, d.Nonce}, values...)...)

	return tag.RowsAffected() == 1, err
}
