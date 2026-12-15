-- Add after the Trading Review baseline. Existing request and task rows retain
-- the parent relationship, adopted locator and known execution identities.
CREATE TABLE trading_raw_artifact_deletion_details (
    request_id bigint PRIMARY KEY REFERENCES trading_deletion_requests(id),
    artifact_version bigint NOT NULL CHECK (artifact_version >= 0),
    unresolved_run_ids uuid[] NOT NULL DEFAULT '{}',
    candidate_storage_id uuid,
    candidate_object_key varchar(160),
    CHECK ((candidate_storage_id IS NULL) = (candidate_object_key IS NULL))
);
