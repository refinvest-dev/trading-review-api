package artifactdeletion

import (
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/deletionworkset"
)

func itoa(value int64) string { return strconv.FormatInt(value, 10) }

// The Raw-only request owns one Raw slot, one legacy artifact namespace and the
// Runs captured with the Normalization inventory. Nothing else is reconstructed.
const expectedCopies = `
SELECT 'RAW_SLOT'::text AS scope_type,o.session_id::text AS scope_id,o.artifact_role::text AS artifact_role
FROM trading_deletion_object_tasks o WHERE o.request_id=$1
UNION ALL
SELECT 'ARTIFACT',o.artifact_id::text,'' FROM trading_deletion_object_tasks o WHERE o.request_id=$1
UNION ALL
SELECT DISTINCT 'RUN',t.run_id::text,'' FROM trading_deletion_runtime_tasks t WHERE t.request_id=$1`

// nextRawCopy offers an invalid pending row first so corrupt evidence is never
// skipped. Otherwise it offers the first copy whose prerequisites are proven:
// a Raw slot or artifact namespace needs no Go upload candidate for the target,
// the artifact namespace also needs its Raw slot, and a Run needs Compute absence.
// The artifact namespace is refused while any source locator points into it.
const nextRawCopy = `
WITH pending AS (
    SELECT c.scope_type::text AS scope_type,c.scope_id,c.artifact_role::text AS artifact_role,
           encode(sha256(convert_to(CASE WHEN c.scope_type='RAW_SLOT'
               THEN 'RAW:' || c.scope_id || ':' || c.artifact_role
               ELSE 'ARTIFACT:' || c.scope_id END,'UTF8')),'hex') AS storage_key
    FROM trading_deletion_copy_tasks c
    WHERE c.request_id=$1 AND c.verified_at IS NULL AND c.scope_type IN ('RAW_SLOT','ARTIFACT','RUN')
), object_copies AS (
    SELECT p.scope_type,p.scope_id,p.artifact_role,o.artifact_id,o.session_id,o.artifact_role AS slot_role,
           COALESCE(o.object_key,'') AS object_key,'' AS run_id,
           CASE p.scope_type WHEN 'RAW_SLOT' THEN 0 ELSE 1 END AS priority,
           (o.artifact_id>0 AND o.session_id>0 AND o.artifact_role IN ('TRADE_HISTORY','POSITION_HISTORY')
            AND ((p.scope_type='RAW_SLOT' AND p.scope_id=o.session_id::text AND p.artifact_role=o.artifact_role)
              OR (p.scope_type='ARTIFACT' AND p.scope_id=o.artifact_id::text AND p.artifact_role=''))
            AND w.account_id=$2 AND s.owner_member_id=$3 AND s.trading_book_id=w.book_id
            AND a.import_session_id=o.session_id AND a.artifact_role=o.artifact_role
            AND a.object_key IS NOT DISTINCT FROM o.object_key
            AND ` + deletionworkset.ArtifactWorkspaceUnreferenced + `) IS TRUE AS valid,
           NOT EXISTS (SELECT 1 FROM trading_raw_upload_candidates u WHERE u.artifact_id=o.artifact_id)
           AND (p.scope_type='RAW_SLOT' OR EXISTS (
               SELECT 1 FROM trading_deletion_copy_tasks c WHERE c.request_id=$1 AND c.scope_type='RAW_SLOT'
                 AND c.scope_id=o.session_id::text AND c.artifact_role=o.artifact_role AND c.verified_at IS NOT NULL)) AS ready
    FROM pending p
    LEFT JOIN trading_deletion_object_tasks o ON o.request_id=$1
        AND ((p.scope_type='RAW_SLOT' AND p.scope_id=o.session_id::text)
          OR (p.scope_type='ARTIFACT' AND p.scope_id=o.artifact_id::text))
    LEFT JOIN trading_deletion_session_tasks w ON w.request_id=$1 AND w.session_id=o.session_id
    LEFT JOIN trading_import_sessions s ON s.id=o.session_id
    LEFT JOIN trading_source_artifacts a ON a.id=o.artifact_id
    WHERE p.scope_type IN ('RAW_SLOT','ARTIFACT')
), run_copies AS (
    SELECT p.scope_type,p.scope_id,p.artifact_role,0::bigint AS artifact_id,0::bigint AS session_id,
           ''::text AS slot_role,''::text AS object_key,p.scope_id AS run_id,2 AS priority,
           (p.artifact_role='' AND p.scope_id ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
            AND COALESCE(t.valid,false)) IS TRUE AS valid,
           COALESCE(t.ready,false) AS ready
    FROM pending p
    LEFT JOIN LATERAL (
        SELECT bool_and((n.owner_member_id=$3 AND w.account_id=$2 AND t.session_id=n.import_session_id
                         AND t.deletion_generation=n.deletion_generation
                         AND t.current_deletion_generation=$4) IS TRUE) AS valid,
               bool_and(t.verified_at IS NOT NULL) AS ready
        FROM trading_deletion_runtime_tasks t
        JOIN trading_normalization_runs n ON n.id::text=t.run_id::text
        JOIN trading_deletion_session_tasks w ON w.request_id=$1 AND w.session_id=n.import_session_id
        WHERE t.request_id=$1 AND t.run_id::text=p.scope_id
    ) t ON true
    WHERE p.scope_type='RUN'
), judged AS (
    SELECT * FROM object_copies UNION ALL SELECT * FROM run_copies
)
SELECT NOT valid,scope_type,COALESCE(artifact_id,0),COALESCE(session_id,0),COALESCE(slot_role,''),object_key,run_id
FROM judged WHERE NOT valid OR ready
ORDER BY valid,priority,scope_id,artifact_role LIMIT 1`
