CREATE TABLE auth_authority_policy (singleton smallint PRIMARY KEY, schema_version smallint NOT NULL, ready boolean NOT NULL);
CREATE TABLE auth_authority_callers (
    caller_id text PRIMARY KEY, enabled boolean NOT NULL, ingress boolean NOT NULL, authority boolean NOT NULL,
    book_create_allowed boolean NOT NULL, book_delete_allowed boolean NOT NULL DEFAULT FALSE
);
INSERT INTO auth_authority_policy VALUES (1,1,TRUE);
INSERT INTO auth_authority_callers (caller_id,enabled,ingress,authority,book_create_allowed) VALUES
    ('core-api',TRUE,TRUE,FALSE,TRUE),('trading-review-api',TRUE,FALSE,TRUE,FALSE);
