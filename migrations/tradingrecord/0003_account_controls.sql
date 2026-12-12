-- Apply with Trading Review writers paused after the Core Account baseline.
-- Deliberately survives deletion of the Account and Member rows.
CREATE TABLE trading_account_controls (
    account_id bigint PRIMARY KEY CHECK (account_id > 0),
    owner_member_id bigint NOT NULL CHECK (owner_member_id > 0)
);

INSERT INTO trading_account_controls (account_id,owner_member_id)
SELECT id,owner_member_id FROM trading_accounts
WHERE id>0 AND owner_member_id>0;
