-- Record-owned storage guard shared by the two Run identity catalogs: Analysis
-- (migrations/analysis/0003) and the Reprocessing candidate. Install after
-- 0003_account_controls.sql and before the catalogs.
CREATE OR REPLACE FUNCTION lock_trading_book_for_run_identity() RETURNS trigger
LANGUAGE plpgsql
SET search_path TO pg_catalog, pg_temp
AS $$
DECLARE
    parent_id bigint;
    account_status text;
    book_status text;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF (NEW.id, NEW.owner_member_id, NEW.trading_book_id)
           IS DISTINCT FROM (OLD.id, OLD.owner_member_id, OLD.trading_book_id) THEN
            RAISE EXCEPTION 'Run identity and scope are immutable'
                USING ERRCODE = '23514', CONSTRAINT = 'trading_run_identity_immutable';
        END IF;
        RETURN NEW;
    END IF;

    IF current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'Run identity registration requires READ COMMITTED'
            USING ERRCODE = '25000';
    END IF;

    -- This invoker function resolves Record tables in the trigger table's schema.
    -- The function-local search_path setting is restored on return.
    PERFORM set_config('search_path', format('pg_catalog, %I, pg_temp', TG_TABLE_SCHEMA), true);

    SELECT account_id INTO parent_id FROM trading_books
    WHERE id = NEW.trading_book_id AND owner_member_id = NEW.owner_member_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Run identity Book scope is unavailable' USING ERRCODE = '23503';
    END IF;

    -- Use the same retained control → Account → Book lock order as Go writers.
    PERFORM account_id FROM trading_account_controls
    WHERE account_id = parent_id AND owner_member_id = NEW.owner_member_id FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Run identity Account control is unavailable' USING ERRCODE = '23503';
    END IF;

    SELECT status INTO account_status FROM trading_accounts
    WHERE id = parent_id AND owner_member_id = NEW.owner_member_id FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Run identity Book scope is unavailable' USING ERRCODE = '23503';
    END IF;

    SELECT status INTO book_status FROM trading_books
    WHERE id = NEW.trading_book_id AND account_id = parent_id AND owner_member_id = NEW.owner_member_id FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Run identity Book scope is unavailable' USING ERRCODE = '23503';
    END IF;

    -- The tombstone read runs after the locks, with a fresh READ COMMITTED snapshot.
    IF account_status IN ('DELETION_PENDING', 'DELETION_FAILED')
       OR book_status IN ('DELETION_PENDING', 'DELETION_FAILED')
       OR EXISTS (
           SELECT 1 FROM trading_deleted_resources
           WHERE owner_member_id = NEW.owner_member_id AND
                 ((target_type = 'TRADING_ACCOUNT' AND target_id = parent_id) OR
                  (target_type = 'TRADING_BOOK' AND target_id = NEW.trading_book_id))
       ) THEN
        RAISE EXCEPTION 'Run identity Book scope is blocked by deletion'
            USING ERRCODE = '23514', CONSTRAINT = 'trading_run_identity_scope_available';
    END IF;

    RETURN NEW;
END;
$$;
