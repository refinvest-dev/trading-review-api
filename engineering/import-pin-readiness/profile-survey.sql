-- Run only after reviewing preflight columns/types for these four public base tables.
-- Raw values, IDs, keys, fingerprints and stored JSON are never returned.
-- 32 KiB is a SURVEY parse budget, not a retrospective legacy validity rule.
BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
SET LOCAL search_path = pg_catalog;
SET LOCAL statement_timeout = '8s';
SET LOCAL lock_timeout = '1s';
SET LOCAL idle_in_transaction_session_timeout = '15s';

SELECT current_setting('transaction_read_only') AS read_only,
       current_setting('transaction_isolation') AS isolation;

WITH bounded AS (
    SELECT octet_length(version_set_json) AS pin_bytes,
           CASE WHEN octet_length(version_set_json) <= 32768 THEN version_set_json END AS bounded_json
    FROM public.trading_import_sessions
), parsed AS (
    SELECT pin_bytes, bounded_json,
           CASE
               WHEN pg_input_is_valid(bounded_json, 'jsonb')
                    AND bounded_json IS JSON OBJECT WITH UNIQUE KEYS THEN bounded_json::jsonb
               ELSE NULL
           END AS node
    FROM bounded
)
SELECT count(*) AS session_rows,
       min(pin_bytes) AS min_pin_bytes,
       max(pin_bytes) AS max_pin_bytes,
       count(*) FILTER (WHERE pin_bytes > 32768) AS outside_survey_parse_budget,
       count(*) FILTER (WHERE node IS NOT NULL) AS bounded_unique_object_rows,
       count(*) FILTER (WHERE bounded_json IS JSON OBJECT
                         AND pg_input_is_valid(bounded_json, 'jsonb')
                         AND NOT (bounded_json IS JSON OBJECT WITH UNIQUE KEYS)) AS duplicate_key_object_rows,
       count(*) FILTER (WHERE bounded_json IS JSON OBJECT
                         AND NOT pg_input_is_valid(bounded_json, 'jsonb')) AS jsonb_unrepresentable_object_rows,
       count(*) FILTER (WHERE node IS NOT NULL
                         AND jsonb_typeof(node->'normalizer') = 'object'
                         AND jsonb_typeof(node->'reconstruction') = 'object') AS nested_nr_object_rows,
       count(*) FILTER (WHERE node ? 'analytics') AS analytics_key_present_rows,
       count(*) FILTER (WHERE jsonb_typeof(node->'analytics') = 'null') AS analytics_null_rows,
       count(*) FILTER (WHERE node #> '{reconstruction,instrumentTermsVersionByInstrument}' = '{}'::jsonb) AS empty_terms_map_rows,
       count(*) FILTER (WHERE jsonb_typeof(node #> '{reconstruction,instrumentTermsVersionByInstrument}') = 'object'
                         AND node #> '{reconstruction,instrumentTermsVersionByInstrument}' <> '{}'::jsonb) AS nonempty_terms_map_rows,
       count(*) FILTER (WHERE node - 'normalizer' - 'reconstruction' - 'analytics' - 'versionSetHash' <> '{}'::jsonb) AS other_root_keys_rows
FROM parsed;

SELECT count(DISTINCT (data_policy_version, retention_policy, masking_policy_version,
                       evidence_retention, deletion_policy_version)) AS distinct_policy_tuples,
       count(*) FILTER (WHERE deletion_pending) AS deletion_pending_rows
FROM public.trading_import_sessions;

SELECT count(*) FILTER (WHERE b.id IS NULL) AS missing_book_rows,
       count(*) FILTER (WHERE b.id IS NOT NULL AND b.owner_member_id <> s.owner_member_id) AS book_owner_mismatch_rows,
       count(*) FILTER (WHERE b.id IS NOT NULL AND a.id IS NULL) AS missing_account_rows,
       count(*) FILTER (WHERE a.id IS NOT NULL AND a.owner_member_id <> s.owner_member_id) AS account_owner_mismatch_rows
FROM public.trading_import_sessions s
LEFT JOIN public.trading_books b ON b.id = s.trading_book_id
LEFT JOIN public.trading_accounts a ON a.id = b.account_id;

WITH mappings AS (
    SELECT resource_id, owner_member_id, count(*) AS mapping_count
    FROM public.trading_idempotency
    WHERE operation_id = 'createTradingImportSession'
    GROUP BY resource_id, owner_member_id
)
SELECT count(*) FILTER (WHERE m.mapping_count IS NULL) AS sessions_without_matching_create_mapping,
       count(*) FILTER (WHERE m.mapping_count > 1) AS sessions_with_multiple_create_mappings
FROM public.trading_import_sessions s
LEFT JOIN mappings m ON m.resource_id = s.id AND m.owner_member_id = s.owner_member_id;

SELECT count(*) AS create_mapping_rows,
       count(*) FILTER (WHERE i.resource_id IS NULL) AS null_resource_rows,
       count(*) FILTER (WHERE i.resource_id IS NOT NULL AND s.id IS NULL) AS missing_session_rows,
       count(*) FILTER (WHERE s.id IS NOT NULL AND i.owner_member_id <> s.owner_member_id) AS owner_mismatch_rows
FROM public.trading_idempotency i
LEFT JOIN public.trading_import_sessions s ON s.id = i.resource_id
WHERE i.operation_id = 'createTradingImportSession';

ROLLBACK;
