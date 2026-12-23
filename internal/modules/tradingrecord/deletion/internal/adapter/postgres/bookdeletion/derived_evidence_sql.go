package bookdeletion

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/postgres/deletionworkset"

// Revision files and local staged output need retained per-item evidence.
// Record owns these worksets. Analysis proves its own Runs absent beside this
// query. Reprocessing is admitted here only with zero affected Runs from the
// original, coordinated count snapshot.
var retainedDerivedEvidence = derivedEvidenceQuery(unresolvedBookChildren,
	`JOIN trading_book_deletion_parents p ON `+bookParentIdentity,
	`s.book_id<>r.target_id OR s.account_id<>p.account_id`)

// derivedEvidenceQuery takes the unfinished child requests of the scope, the
// join of its parent record and the predicate that rejects a captured Session.
func derivedEvidenceQuery(unresolvedChildren, parentJoin, foreignSession string) string {
	return `
WITH expected_copies(request_id, scope_type, scope_id, artifact_role) AS (
` + deletionworkset.CopyScopes + `
), captured_copies AS (
    SELECT request_id,scope_type,scope_id,artifact_role FROM trading_deletion_copy_tasks WHERE request_id=$1
), copy_proofs AS (
    SELECT verified_at FROM trading_deletion_copy_tasks WHERE request_id=$1
    UNION ALL SELECT verified_at FROM trading_deletion_revision_tasks WHERE request_id=$1
    UNION ALL SELECT legacy_copies_verified_at FROM trading_deletion_worksets WHERE request_id=$1
), ` + unresolvedChildren + `
SELECT r.reprocessing_run_count=0
       AND isfinite(w.captured_at) AND w.captured_at=r.requested_at
       AND r.import_session_count=(SELECT count(*) FROM trading_deletion_session_tasks WHERE request_id=$1)
           +` + deletionworkset.DelegatedSessions + `
       AND r.artifact_count=(SELECT count(*) FROM trading_deletion_object_tasks WHERE request_id=$1)
           +` + deletionworkset.DelegatedArtifacts + `
       AND r.ledger_revision_count=(SELECT count(*) FROM trading_deletion_revision_tasks WHERE request_id=$1)
           +` + deletionworkset.DelegatedRevisions + `
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_session_tasks s
           WHERE s.request_id=$1 AND (` + foreignSession + ` OR s.session_id<=0))
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_object_tasks a
           WHERE a.request_id=$1 AND (a.artifact_id<=0 OR NOT EXISTS (
               SELECT 1 FROM trading_deletion_session_tasks s WHERE s.request_id=$1 AND s.session_id=a.session_id)))
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_revision_tasks v
           WHERE v.request_id=$1 AND v.revision_id='00000000-0000-0000-0000-000000000000')
       AND NOT EXISTS (SELECT * FROM expected_copies EXCEPT SELECT * FROM captured_copies)
       AND NOT EXISTS (SELECT * FROM captured_copies EXCEPT SELECT * FROM expected_copies)
       AND NOT EXISTS (SELECT 1 FROM copy_proofs f
           WHERE f.verified_at IS NULL OR NOT isfinite(f.verified_at)
               OR f.verified_at NOT BETWEEN w.captured_at AND copies.verified_at)
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_runtime_tasks t WHERE t.request_id=$1
           AND (t.verified_at IS NULL OR NOT isfinite(t.verified_at)
               OR t.verified_at NOT BETWEEN w.captured_at AND runtime.verified_at
               OR NOT EXISTS (SELECT 1 FROM trading_deletion_session_tasks s
                   WHERE s.request_id=$1 AND s.session_id=t.session_id)))
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_dispatch_tasks d WHERE d.request_id=$1
           AND NOT EXISTS (SELECT 1 FROM trading_deletion_runtime_tasks t
               WHERE t.request_id=$1 AND t.run_id=d.run_id))
       AND NOT EXISTS (SELECT 1 FROM unresolved_children) AND ` + deletionworkset.DelegatedSessionsRemoved + `
FROM trading_deletion_requests r
` + parentJoin + `
JOIN trading_deletion_worksets w ON w.request_id=r.id
JOIN trading_deletion_checkpoints copies ON copies.request_id=r.id AND copies.component='TEMPORARY_COPIES'
JOIN trading_deletion_checkpoints runtime ON runtime.request_id=r.id AND runtime.component='COMPUTE_RUNTIME'
WHERE r.id=$1`
}
