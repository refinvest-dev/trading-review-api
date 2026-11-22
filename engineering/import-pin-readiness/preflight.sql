-- PostgreSQL 16+, public schema candidate only. Review the target before execution.
-- This survey does not establish migration history, writer handover or legacy proof.
BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
SET LOCAL search_path = pg_catalog;
SET LOCAL statement_timeout = '8s';
SET LOCAL lock_timeout = '1s';
SET LOCAL idle_in_transaction_session_timeout = '15s';

SELECT current_setting('transaction_read_only') AS read_only,
       current_setting('transaction_isolation') AS isolation,
       current_setting('server_version_num')::integer AS server_version_num;

SELECT names.relation_name, c.relkind,
       c.oid IS NOT NULL AND c.relkind IN ('r', 'p') AS base_table_present
FROM (VALUES ('trading_import_sessions'), ('trading_books'), ('trading_accounts'),
             ('trading_idempotency'), ('trading_normalization_runs'),
             ('trading_import_pin_origins'), ('trading_import_pin_artifacts'),
             ('flyway_schema_history'), ('integration_core_trading_migrations')) AS names(relation_name)
LEFT JOIN pg_namespace n ON n.nspname = 'public'
LEFT JOIN pg_class c ON c.relnamespace = n.oid AND c.relname = names.relation_name
ORDER BY names.relation_name;

SELECT table_name, column_name, data_type, udt_name, is_nullable
FROM information_schema.columns
WHERE table_schema = 'public'
  AND table_name IN ('trading_import_sessions', 'trading_books', 'trading_accounts',
                     'trading_idempotency', 'trading_normalization_runs',
                     'trading_import_pin_origins', 'trading_import_pin_artifacts')
ORDER BY table_name, ordinal_position;

SELECT c.relname AS relation_name, con.conname, con.contype, con.convalidated,
       con.condeferrable, con.condeferred
FROM pg_constraint con
JOIN pg_class c ON c.oid = con.conrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = 'public'
  AND c.relname IN ('trading_import_sessions', 'trading_books', 'trading_accounts',
                    'trading_idempotency', 'trading_import_pin_origins', 'trading_import_pin_artifacts')
ORDER BY c.relname, con.conname;

-- Exact Core-owned relation names only; a nonpublic test schema is not a target selector.
SELECT count(*) AS all_schema_required_relation_count,
       count(DISTINCT n.oid) AS schemas_with_required_relations
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p')
  AND n.nspname NOT IN ('pg_catalog', 'information_schema')
  AND c.relname IN ('trading_import_sessions', 'trading_books', 'trading_accounts', 'trading_idempotency');

ROLLBACK;
