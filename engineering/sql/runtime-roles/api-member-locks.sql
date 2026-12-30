-- Candidate, not an adopted migration. The Member lock functions that the Go API calls while it commits a write.
-- Run as the owner of the Auth tables, after every member-authority-*-candidate.sql of Core that creates one.
--   psql -v ON_ERROR_STOP=1 -1 -v api_role=<role> -v auth_schema=<schema> -f api-member-locks.sql
-- The API reads no Member or Auth table itself. The Worker calls none of these.
SET LOCAL search_path = :"auth_schema";

GRANT USAGE ON SCHEMA :"auth_schema" TO :"api_role";

GRANT EXECUTE ON FUNCTION lock_trading_account_create_member(bigint, bigint) TO :"api_role";
GRANT EXECUTE ON FUNCTION lock_trading_account_delete_member(bigint, bigint) TO :"api_role";
GRANT EXECUTE ON FUNCTION lock_trading_analysis_admit_member(bigint, bigint) TO :"api_role";
GRANT EXECUTE ON FUNCTION lock_trading_book_create_member(bigint, bigint) TO :"api_role";
GRANT EXECUTE ON FUNCTION lock_trading_book_delete_member(bigint, bigint) TO :"api_role";
GRANT EXECUTE ON FUNCTION lock_trading_import_create_member(bigint, bigint) TO :"api_role";
GRANT EXECUTE ON FUNCTION lock_trading_import_retry_member(bigint, bigint) TO :"api_role";
GRANT EXECUTE ON FUNCTION lock_trading_import_session_delete_member(bigint, bigint) TO :"api_role";
GRANT EXECUTE ON FUNCTION lock_trading_import_upload_member(bigint, bigint) TO :"api_role";
GRANT EXECUTE ON FUNCTION lock_trading_import_validate_member(bigint, bigint) TO :"api_role";
GRANT EXECUTE ON FUNCTION lock_trading_source_artifact_delete_member(bigint, bigint) TO :"api_role";
