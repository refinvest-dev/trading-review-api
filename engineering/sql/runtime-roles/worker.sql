-- Candidate, not an adopted migration. What the Go Worker process needs on the trading tables, in any Worker mode.
-- Order and undo: engineering/ACTIVATION_PLAN.md. Run as the owner of the trading tables, in one transaction,
-- after every Core and Go migration of the plan. A missing relation stops the transaction.
--   psql -v ON_ERROR_STOP=1 -1 -v worker_role=<role> -v trading_schema=<schema> -f worker.sql
-- UPDATE of one column is there for SELECT ... FOR UPDATE, which needs it. The process does not write that column.
SET LOCAL search_path = :"trading_schema";

GRANT USAGE ON SCHEMA :"trading_schema" TO :"worker_role";

-- Account, Book and shared control
GRANT SELECT, UPDATE (account_id) ON trading_account_controls TO :"worker_role";
GRANT SELECT, UPDATE (id), DELETE ON trading_accounts TO :"worker_role";
GRANT SELECT, UPDATE, DELETE ON trading_books TO :"worker_role";
GRANT SELECT, INSERT ON trading_deleted_resources TO :"worker_role";
GRANT SELECT, UPDATE (last_millisecond, sequence) ON trading_review_snowflake_nodes TO :"worker_role";

-- Import and raw files
GRANT SELECT, INSERT, UPDATE, DELETE ON trading_artifact_read_grants TO :"worker_role";
GRANT SELECT, DELETE ON trading_import_pin_origins TO :"worker_role";
GRANT SELECT, UPDATE, DELETE ON trading_import_sessions TO :"worker_role";
GRANT SELECT, UPDATE, DELETE ON trading_raw_upload_candidates TO :"worker_role";
GRANT SELECT, UPDATE, DELETE ON trading_source_artifacts TO :"worker_role";

-- Normalization
GRANT SELECT, INSERT, UPDATE, DELETE ON trading_normalization_ack_dispatches TO :"worker_role";
GRANT SELECT, INSERT, UPDATE, DELETE ON trading_normalization_attempts TO :"worker_role";
GRANT SELECT, INSERT, DELETE ON trading_normalization_audit TO :"worker_role";
GRANT SELECT, INSERT, UPDATE, DELETE ON trading_normalization_dispatches TO :"worker_role";
GRANT SELECT, INSERT, UPDATE, DELETE ON trading_normalization_result_staging TO :"worker_role";
GRANT SELECT, UPDATE, DELETE ON trading_normalization_runs TO :"worker_role";
GRANT SELECT, INSERT, UPDATE (item_sort_key), DELETE ON trading_normalization_staged_items TO :"worker_role";
GRANT SELECT ON trading_normalization_transition TO :"worker_role";

-- Ledger
GRANT SELECT, INSERT, DELETE ON trading_ledger_allocations TO :"worker_role";
GRANT SELECT, INSERT, DELETE ON trading_ledger_analytics_supplement TO :"worker_role";
GRANT SELECT, INSERT, DELETE ON trading_ledger_review_units TO :"worker_role";
GRANT SELECT, INSERT, DELETE ON trading_ledger_revision_records TO :"worker_role";
GRANT SELECT, INSERT, DELETE ON trading_ledger_revisions TO :"worker_role";
GRANT SELECT, INSERT, DELETE ON trading_records TO :"worker_role";
GRANT SELECT, INSERT, DELETE ON trading_source_evidence_snapshots TO :"worker_role";

-- Analysis
GRANT SELECT, UPDATE, DELETE ON trading_analysis_dispatches TO :"worker_role";
GRANT SELECT, INSERT, DELETE ON trading_analysis_input_bindings TO :"worker_role";
GRANT SELECT, INSERT, DELETE ON trading_analysis_input_files TO :"worker_role";
GRANT SELECT, INSERT, UPDATE, DELETE ON trading_analysis_input_grants TO :"worker_role";
GRANT SELECT, INSERT, UPDATE, DELETE ON trading_analysis_result_acks TO :"worker_role";
GRANT SELECT, INSERT, DELETE ON trading_analysis_result_chunks TO :"worker_role";
GRANT SELECT, INSERT, DELETE ON trading_analysis_result_memberships TO :"worker_role";
GRANT SELECT, INSERT, DELETE ON trading_analysis_result_metrics TO :"worker_role";
GRANT SELECT, INSERT, DELETE ON trading_analysis_result_pairs TO :"worker_role";
GRANT SELECT, INSERT, DELETE ON trading_analysis_result_units TO :"worker_role";
GRANT SELECT, INSERT, UPDATE, DELETE ON trading_analysis_results TO :"worker_role";
GRANT SELECT, DELETE ON trading_analysis_run_identities TO :"worker_role";
GRANT SELECT, UPDATE ON trading_analysis_run_keys TO :"worker_role";
GRANT SELECT, UPDATE, DELETE ON trading_analysis_runs TO :"worker_role";

-- Deletion requests and their inventories
GRANT SELECT, INSERT ON trading_account_deletion_book_primary TO :"worker_role";
GRANT SELECT, INSERT ON trading_account_deletion_book_proofs TO :"worker_role";
GRANT SELECT ON trading_account_deletion_book_scope TO :"worker_role";
GRANT SELECT, UPDATE (book_id) ON trading_account_deletion_books TO :"worker_role";
GRANT SELECT ON trading_account_deletion_retained_book_scope TO :"worker_role";
GRANT SELECT, INSERT ON trading_account_deletion_revision_books TO :"worker_role";
GRANT SELECT ON trading_account_deletion_unresolved_books TO :"worker_role";
GRANT SELECT, UPDATE ON trading_analysis_account_deletion_tasks TO :"worker_role";
GRANT SELECT ON trading_analysis_account_deletion_worksets TO :"worker_role";
GRANT SELECT, UPDATE ON trading_analysis_book_deletion_tasks TO :"worker_role";
GRANT SELECT ON trading_analysis_book_deletion_worksets TO :"worker_role";
GRANT SELECT, UPDATE ON trading_analysis_session_deletion_tasks TO :"worker_role";
GRANT SELECT ON trading_analysis_session_deletion_worksets TO :"worker_role";
GRANT SELECT, UPDATE (book_id) ON trading_book_deletion_parents TO :"worker_role";
GRANT SELECT, INSERT ON trading_deletion_checkpoints TO :"worker_role";
GRANT SELECT, UPDATE ON trading_deletion_copy_tasks TO :"worker_role";
GRANT SELECT ON trading_deletion_delegated_sessions TO :"worker_role";
GRANT SELECT ON trading_deletion_dispatch_tasks TO :"worker_role";
GRANT SELECT, UPDATE ON trading_deletion_object_tasks TO :"worker_role";
GRANT SELECT, UPDATE ON trading_deletion_requests TO :"worker_role";
GRANT SELECT, UPDATE ON trading_deletion_revision_tasks TO :"worker_role";
GRANT SELECT, UPDATE ON trading_deletion_runtime_tasks TO :"worker_role";
GRANT SELECT, UPDATE (session_id) ON trading_deletion_session_tasks TO :"worker_role";
GRANT SELECT, UPDATE ON trading_deletion_worksets TO :"worker_role";
GRANT SELECT, UPDATE ON trading_raw_artifact_deletion_details TO :"worker_role";
GRANT SELECT ON trading_reprocessing_account_deletion_tasks TO :"worker_role";
GRANT SELECT ON trading_reprocessing_account_deletion_worksets TO :"worker_role";
GRANT SELECT ON trading_reprocessing_book_deletion_tasks TO :"worker_role";
GRANT SELECT ON trading_reprocessing_book_deletion_worksets TO :"worker_role";
GRANT SELECT ON trading_reprocessing_run_identities TO :"worker_role";
GRANT SELECT ON trading_reprocessing_session_deletion_worksets TO :"worker_role";
