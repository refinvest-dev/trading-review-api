-- Candidate. Read-only: one row for each thing a Go runtime role may do that it should not. No row means it passed.
--   psql -v ON_ERROR_STOP=1 -v role=<role> -v trading_schema=<schema> -f check.sql
-- The table privileges themselves are what api.sql and worker.sql grant; this looks for what came another way,
-- such as ownership, membership in another role or a grant to PUBLIC.
WITH target AS (
    SELECT oid, rolname, rolsuper, rolcreatedb, rolcreaterole, rolreplication, rolbypassrls
    FROM pg_roles WHERE rolname = :'role'
), relation AS (
    SELECT c.oid, n.nspname, c.relname, c.relowner
    FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
    WHERE c.relkind IN ('r', 'p', 'v', 'm', 'f')
      AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg\_%'
)
SELECT 'ROLE_MISSING' AS finding, :'role' AS subject WHERE NOT EXISTS (SELECT 1 FROM target)
UNION ALL
SELECT 'ROLE_ATTRIBUTE', a.name FROM target t CROSS JOIN LATERAL (VALUES
    ('SUPERUSER', t.rolsuper), ('CREATEDB', t.rolcreatedb), ('CREATEROLE', t.rolcreaterole),
    ('REPLICATION', t.rolreplication), ('BYPASSRLS', t.rolbypassrls)) AS a(name, held) WHERE a.held
UNION ALL
SELECT 'MEMBER_OF_ROLE', r.rolname FROM target t
    JOIN pg_auth_members m ON m.member = t.oid JOIN pg_roles r ON r.oid = m.roleid
UNION ALL
SELECT 'CAN_CREATE_IN_SCHEMA', n.nspname FROM target t JOIN pg_namespace n
    ON n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema' AND has_schema_privilege(t.oid, n.oid, 'CREATE')
UNION ALL
SELECT 'OWNS_RELATION', r.nspname || '.' || r.relname FROM target t JOIN relation r ON r.relowner = t.oid
UNION ALL
SELECT 'CAN_REACH_FOREIGN_TABLE', r.nspname || '.' || r.relname FROM target t JOIN relation r
    ON NOT (r.nspname = :'trading_schema' AND r.relname LIKE 'trading\_%')
   AND (has_table_privilege(t.oid, r.oid, 'SELECT, INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER')
        OR has_any_column_privilege(t.oid, r.oid, 'SELECT, INSERT, UPDATE, REFERENCES'))
UNION ALL
SELECT 'CAN_TRUNCATE_OR_ADD_TRIGGER', r.nspname || '.' || r.relname FROM target t JOIN relation r
    ON r.nspname = :'trading_schema' AND r.relname LIKE 'trading\_%'
   AND has_table_privilege(t.oid, r.oid, 'TRUNCATE, TRIGGER, REFERENCES')
ORDER BY 1, 2;
