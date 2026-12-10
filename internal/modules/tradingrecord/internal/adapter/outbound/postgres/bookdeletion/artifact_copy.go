package bookdeletion

import (
	"context"
	"errors"
	"math"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (s *Store) PlanArtifactCopy(ctx context.Context, lease bookdelete.Lease) (bookdelete.ArtifactCopyPlan, error) {
	plan, err := s.loadArtifactCopy(ctx, lease)
	if err != nil {
		return bookdelete.ArtifactCopyPlan{}, err
	}
	plan.ExecuteBefore, err = s.cancellationExecutionWindow(ctx, lease)
	if err != nil {
		return bookdelete.ArtifactCopyPlan{}, err
	}
	return plan, nil
}

func (s *Store) FinishArtifactCopy(ctx context.Context, lease bookdelete.Lease, target bookdelete.ArtifactCopyTarget, result bookdelete.CopyResult) error {
	if target.ArtifactID <= 0 || lease.Version == math.MaxInt64 ||
		(result != bookdelete.CopyAbsent && result != bookdelete.CopyPending) {
		return bookdelete.ErrIntegrity
	}
	current, err := s.loadArtifactCopy(ctx, lease)
	if err != nil {
		return err
	}
	if current.Target != target || (result == bookdelete.CopyAbsent && !current.Ready) {
		return bookdelete.ErrIntegrity
	}

	if target.Kind == bookdelete.RawSlotCopy {
		return s.finishCopy(ctx, lease, string(target.Kind), strconv.FormatInt(target.SessionID, 10), target.Role, result)
	}
	return s.finishCopy(ctx, lease, string(target.Kind), strconv.FormatInt(target.ArtifactID, 10), "", result)
}

func (s *Store) loadArtifactCopy(ctx context.Context, lease bookdelete.Lease) (bookdelete.ArtifactCopyPlan, error) {
	if err := s.requireReadCommitted(ctx); err != nil {
		return bookdelete.ArtifactCopyPlan{}, err
	}
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return bookdelete.ArtifactCopyPlan{}, unavailable(err)
	}
	parent, err := s.lockExecutionScope(ctx, lease)
	if err != nil {
		return bookdelete.ArtifactCopyPlan{}, err
	}
	if err := s.lockExecutionRequest(ctx, lease); err != nil {
		return bookdelete.ArtifactCopyPlan{}, err
	}
	if _, err := s.cancellationExecutionWindow(ctx, lease); err != nil {
		return bookdelete.ArtifactCopyPlan{}, err
	}

	var plan bookdelete.ArtifactCopyPlan
	var valid bool
	target := &plan.Target
	err = s.scope.Scan(ctx, s.pool, nextArtifactCopy,
		[]any{lease.RequestID, int64(parent), lease.BookID, lease.OwnerID},
		&target.Kind, &target.ArtifactID, &target.SessionID, &target.Role, &target.ObjectKey, &valid, &plan.Ready)
	if errors.Is(err, pgx.ErrNoRows) {
		return bookdelete.ArtifactCopyPlan{}, nil
	}
	if err != nil {
		return bookdelete.ArtifactCopyPlan{}, unavailable(err)
	}
	if !valid {
		return bookdelete.ArtifactCopyPlan{}, bookdelete.ErrIntegrity
	}
	return plan, nil
}

// A physical namespace is disposable only while no source row refers to its
// workspace or to a publishing file. Check across Books in case of bad linkage.
const nextArtifactCopy = `
WITH pending AS (
    SELECT scope_type, scope_id, artifact_role,
           CASE WHEN pg_input_is_valid(scope_id,'bigint') THEN scope_id::bigint END AS id
    FROM trading_deletion_copy_tasks
    WHERE request_id=$1 AND scope_type IN ('RAW_SLOT','ARTIFACT') AND verified_at IS NULL
    ORDER BY (scope_type='ARTIFACT'), scope_id, artifact_role LIMIT 1
), target AS (
    SELECT p.*, x.artifact_id, x.session_id, x.artifact_role AS slot_role, x.object_key, x.matches,
           encode(sha256(convert_to(CASE WHEN p.scope_type='RAW_SLOT'
                   THEN 'RAW:' || p.scope_id || ':' || p.artifact_role
                   ELSE 'ARTIFACT:' || p.scope_id END,'UTF8')),'hex') AS storage_key
    FROM pending p
    LEFT JOIN LATERAL (
        SELECT o.*, count(*) OVER () AS matches
        FROM trading_deletion_object_tasks o WHERE o.request_id=$1 AND
            ((p.scope_type='RAW_SLOT' AND o.session_id=p.id AND o.artifact_role=p.artifact_role)
             OR (p.scope_type='ARTIFACT' AND o.artifact_id=p.id))
        ORDER BY o.artifact_id LIMIT 1
    ) x ON true
)
SELECT p.scope_type,COALESCE(p.artifact_id,0),COALESCE(p.session_id,0),
       COALESCE(p.slot_role,''),COALESCE(p.object_key,''),
       (p.scope_id=p.id::text AND p.id>0 AND p.matches=1 AND p.artifact_id>0 AND p.session_id>0
        AND p.slot_role IN ('TRADE_HISTORY','POSITION_HISTORY')
        AND (p.scope_type='RAW_SLOT' OR p.artifact_role='')
        AND w.account_id=$2 AND w.book_id=$3 AND s.owner_member_id=$4 AND s.trading_book_id=$3
        AND a.import_session_id=p.session_id AND a.artifact_role=p.slot_role
        AND a.object_key IS NOT DISTINCT FROM p.object_key
        AND NOT EXISTS (
            SELECT 1 FROM trading_source_artifacts owned
            WHERE lower(owned.object_key) LIKE 'workspaces/data/' || p.storage_key || '/%'
               OR (lower(owned.object_key) LIKE 'objects/' || p.storage_key || '/%'
                   AND lower(owned.object_key) LIKE '%.publishing')
        )) IS TRUE,
       EXISTS (SELECT 1 FROM trading_deletion_copy_tasks c WHERE c.request_id=$1
            AND c.scope_type='SESSION' AND c.scope_id=p.session_id::text
            AND c.artifact_role='' AND c.verified_at IS NOT NULL)
       AND NOT EXISTS (SELECT 1 FROM trading_raw_upload_candidates c WHERE c.import_session_id=p.session_id)
       AND (p.scope_type='RAW_SLOT' OR EXISTS (
            SELECT 1 FROM trading_deletion_copy_tasks c WHERE c.request_id=$1
              AND c.scope_type='RAW_SLOT' AND c.scope_id=p.session_id::text
              AND c.artifact_role=p.slot_role AND c.verified_at IS NOT NULL))
FROM target p
LEFT JOIN trading_deletion_session_tasks w ON w.request_id=$1 AND w.session_id=p.session_id
LEFT JOIN trading_import_sessions s ON s.id=p.session_id
LEFT JOIN trading_source_artifacts a ON a.id=p.artifact_id`
