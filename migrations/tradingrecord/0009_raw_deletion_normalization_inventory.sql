-- Seal the captured Normalization workset for new Go Raw-only requests.
-- A NULL on an existing request is unverified and is not backfilled.
ALTER TABLE trading_raw_artifact_deletion_details
    ADD COLUMN normalization_inventory_hash bytea
    CHECK (octet_length(normalization_inventory_hash) = 32);
