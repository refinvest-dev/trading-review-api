-- Candidate, not an adopted migration. What the Go API process needs on the trading tables, and nothing else.
-- Order and undo: engineering/ACTIVATION_PLAN.md. Run as the owner of the trading tables, in one transaction,
-- after every Core and Go migration of the plan. A missing relation stops the transaction, so this is also the
-- check that the installation is complete.
--   psql -v ON_ERROR_STOP=1 -1 -v api_role=<role> -v trading_schema=<schema> -f api.sql
-- UPDATE of one column is there for SELECT ... FOR UPDATE, which needs it. The process does not write that column.
SET LOCAL search_path = :"trading_schema";

GRANT USAGE ON SCHEMA :"trading_schema" TO :"api_role";

-- Account, Book and shared control
GRANT SELECT, INSERT, UPDATE (account_id) ON trading_account_controls TO :"api_role";
GRANT SELECT, INSERT, UPDATE ON trading_accounts TO :"api_role";
GRANT SELECT, INSERT, UPDATE ON trading_books TO :"api_role";
GRANT SELECT, INSERT ON trading_deleted_resources TO :"api_role";
GRANT SELECT, INSERT, UPDATE ON trading_idempotency TO :"api_role";
GRANT SELECT, UPDATE (last_millisecond, sequence) ON trading_review_snowflake_nodes TO :"api_role";

-- Import and raw files
GRANT SELECT, UPDATE, DELETE ON trading_artifact_read_grants TO :"api_role";
GRANT SELECT, INSERT, UPDATE (content_sha256) ON trading_import_pin_artifacts TO :"api_role";
GRANT SELECT, INSERT ON trading_import_pin_origins TO :"api_role";
GRANT SELECT, INSERT, UPDATE ON trading_import_sessions TO :"api_role";
GRANT SELECT, INSERT, UPDATE, DELETE ON trading_raw_upload_candidates TO :"api_role";
GRANT SELECT, INSERT, UPDATE ON trading_source_artifacts TO :"api_role";

-- Normalization
GRANT SELECT, INSERT ON trading_normalization_attempts TO :"api_role";
GRANT SELECT, INSERT ON trading_normalization_audit TO :"api_role";
GRANT SELECT, INSERT, UPDATE ON trading_normalization_dispatches TO :"api_role";
GRANT SELECT, INSERT, UPDATE ON trading_normalization_runs TO :"api_role";
GRANT SELECT ON trading_normalization_transition TO :"api_role";

-- Ledger
GRANT SELECT ON trading_ledger_analytics_supplement TO :"api_role";
GRANT SELECT ON trading_ledger_review_units TO :"api_role";
GRANT SELECT ON trading_ledger_revision_records TO :"api_role";
GRANT SELECT ON trading_ledger_revisions TO :"api_role";
GRANT SELECT ON trading_records TO :"api_role";
GRANT SELECT ON trading_source_evidence_snapshots TO :"api_role";

-- Analysis
GRANT SELECT, INSERT ON trading_analysis_dispatches TO :"api_role";
GRANT SELECT ON trading_analysis_input_bindings TO :"api_role";
GRANT SELECT ON trading_analysis_input_files TO :"api_role";
GRANT SELECT, UPDATE ON trading_analysis_input_grants TO :"api_role";
GRANT SELECT ON trading_analysis_result_memberships TO :"api_role";
GRANT SELECT ON trading_analysis_result_metrics TO :"api_role";
GRANT SELECT ON trading_analysis_result_pairs TO :"api_role";
GRANT SELECT ON trading_analysis_result_units TO :"api_role";
GRANT SELECT ON trading_analysis_results TO :"api_role";
GRANT SELECT, INSERT ON trading_analysis_run_identities TO :"api_role";
GRANT SELECT, INSERT, UPDATE ON trading_analysis_run_keys TO :"api_role";
GRANT SELECT, INSERT, UPDATE (id) ON trading_analysis_runs TO :"api_role";

-- Deletion requests and their inventories
GRANT SELECT ON trading_account_deletion_book_scope TO :"api_role";
GRANT SELECT, INSERT ON trading_account_deletion_books TO :"api_role";
GRANT SELECT, INSERT ON trading_account_deletion_unresolved_books TO :"api_role";
GRANT SELECT, INSERT ON trading_analysis_account_deletion_tasks TO :"api_role";
GRANT SELECT, INSERT ON trading_analysis_account_deletion_worksets TO :"api_role";
GRANT SELECT, INSERT ON trading_analysis_book_deletion_tasks TO :"api_role";
GRANT SELECT, INSERT ON trading_analysis_book_deletion_worksets TO :"api_role";
GRANT SELECT, INSERT ON trading_analysis_session_deletion_tasks TO :"api_role";
GRANT SELECT, INSERT ON trading_analysis_session_deletion_worksets TO :"api_role";
GRANT SELECT, INSERT, UPDATE (book_id) ON trading_book_deletion_parents TO :"api_role";
GRANT SELECT ON trading_deletion_checkpoints TO :"api_role";
GRANT SELECT, INSERT ON trading_deletion_copy_tasks TO :"api_role";
GRANT SELECT, INSERT ON trading_deletion_delegated_sessions TO :"api_role";
GRANT SELECT, INSERT ON trading_deletion_dispatch_tasks TO :"api_role";
GRANT SELECT, INSERT ON trading_deletion_object_tasks TO :"api_role";
GRANT SELECT, INSERT, UPDATE (id) ON trading_deletion_requests TO :"api_role";
GRANT SELECT, INSERT ON trading_deletion_revision_tasks TO :"api_role";
GRANT SELECT, INSERT ON trading_deletion_runtime_tasks TO :"api_role";
GRANT SELECT, INSERT ON trading_deletion_session_tasks TO :"api_role";
GRANT SELECT, INSERT ON trading_deletion_worksets TO :"api_role";
GRANT SELECT, INSERT, UPDATE (normalization_inventory_hash) ON trading_raw_artifact_deletion_details TO :"api_role";
GRANT SELECT, INSERT ON trading_reprocessing_account_deletion_tasks TO :"api_role";
GRANT SELECT, INSERT ON trading_reprocessing_account_deletion_worksets TO :"api_role";
GRANT SELECT, INSERT ON trading_reprocessing_book_deletion_tasks TO :"api_role";
GRANT SELECT, INSERT ON trading_reprocessing_book_deletion_worksets TO :"api_role";
GRANT SELECT ON trading_reprocessing_run_identities TO :"api_role";
GRANT SELECT, INSERT ON trading_reprocessing_session_deletion_worksets TO :"api_role";
