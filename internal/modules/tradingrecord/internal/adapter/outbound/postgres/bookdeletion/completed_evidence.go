package bookdeletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// VerifyCompletedEvidence reads the original receipt under the Account
// dependency transaction's control and Book request locks.
func (s *Store) VerifyCompletedEvidence(ctx context.Context, ref bookdelete.CompletedBook) error {
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return unavailable(err)
	}

	var valid bool
	err := s.scope.Scan(ctx, s.pool, completedBookCheckpoints,
		[]any{ref.RequestID, ref.OwnerID, ref.BookID, ref.AccountID, ref.Generation, ref.Version, ref.CompletedAt}, &valid)
	if err != nil {
		return unavailable(err)
	}
	if !valid {
		return bookdelete.ErrIntegrity
	}
	if err := s.verifyRetainedDerivedEvidence(ctx, ref.RequestID); err != nil {
		return err
	}

	verified, err := s.verifyCompletionMaterial(ctx, ref.RequestID, ref.BookID)
	if err != nil {
		return err
	}
	if !verified {
		return bookdelete.ErrIntegrity
	}

	return nil
}

const completedBookCheckpoints = executionDecisionTime + `
SELECT EXISTS(
    SELECT 1 FROM trading_deletion_requests r CROSS JOIN decision
    ` + primaryPurgePrerequisites + joinPrimaryCheckpoint + `
    JOIN trading_deletion_checkpoints d ON d.request_id=r.id AND d.component='DERIVED_RESULTS'
    WHERE r.id=$1 AND r.owner_member_id=$2 AND r.target_id=$3 AND r.deletion_generation=$5 AND r.version=$6
        AND r.state='COMPLETED' AND r.completed_at=$7 AND isfinite(r.completed_at)
        AND r.completed_at BETWEEN GREATEST(r.requested_at,r.revoked_at) AND LEAST(r.updated_at,decision.at)
        AND isfinite(r.revoked_at) AND r.revoked_at>=r.requested_at AND r.failure_code IS NULL
        AND r.execution_lease_token IS NULL AND r.execution_lease_expires_at IS NULL
        AND ` + originalBookCarrier + `
        AND EXISTS (SELECT 1 FROM trading_book_deletion_parents b
            WHERE b.request_id=r.id AND b.owner_member_id=$2 AND b.account_id=$4
              AND b.book_id=$3 AND b.deletion_generation=$5)
        AND (` + validRetainedPrimaryCheckpoint + `)
        AND d.verified_at BETWEEN p.verified_at AND r.completed_at
        AND (SELECT count(*)=6 AND bool_and(isfinite(c.verified_at)
                AND c.verified_at BETWEEN r.requested_at AND r.completed_at
                AND c.component IN ('COMPUTE_RUNTIME','DERIVED_RESULTS','PRIMARY_DATA',
                    'RAW_KEYS','RAW_OBJECTS','TEMPORARY_COPIES'))
            FROM trading_deletion_checkpoints c WHERE c.request_id=r.id)
)`
