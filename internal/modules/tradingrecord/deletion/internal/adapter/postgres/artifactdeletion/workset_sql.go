package artifactdeletion

const captureRuntime = `
WITH runs AS (
    SELECT id,attempt_token,compute_job_id,deletion_generation,import_session_id
    FROM trading_normalization_runs WHERE id=ANY(($2::text[])::uuid[])
), attempts AS (
    SELECT r.id,r.attempt_token,r.compute_job_id,r.deletion_generation,r.import_session_id,0 AS priority FROM runs r
    UNION ALL
    SELECT r.id,a.attempt_token,a.compute_job_id,r.deletion_generation,r.import_session_id,1
    FROM runs r JOIN trading_normalization_attempts a ON a.run_id=r.id
)
INSERT INTO trading_deletion_runtime_tasks
    (request_id,run_id,attempt_token,compute_job_id,deletion_generation,current_deletion_generation,session_id)
SELECT DISTINCT ON (id,attempt_token) $1,id,attempt_token,compute_job_id,deletion_generation,$3,import_session_id
FROM attempts
ORDER BY id,attempt_token,(compute_job_id IS NULL),priority`

const captureDispatches = `
INSERT INTO trading_deletion_dispatch_tasks(request_id,dispatch_id,run_id,compute_key)
SELECT $1,id,run_id,compute_key FROM trading_normalization_dispatches WHERE run_id=ANY(($2::text[])::uuid[])`

const captureCopies = `
INSERT INTO trading_deletion_copy_tasks(request_id,scope_type,scope_id,artifact_role)
SELECT $1,'RAW_SLOT',session_id::text,artifact_role FROM trading_deletion_object_tasks WHERE request_id=$1
UNION
SELECT $1,'ARTIFACT',artifact_id::text,'' FROM trading_deletion_object_tasks WHERE request_id=$1
UNION
SELECT $1,'RUN',id::text,'' FROM unnest(($2::text[])::uuid[]) AS r(id)`
