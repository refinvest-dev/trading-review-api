// Package runrow reads a stored trading_analysis_runs row, so admission and the queries restore a Run
// the same way.
package runrow

import (
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
)

// Columns is the select list Scan reads, in its order.
const Columns = `id,owner_member_id,trading_book_id,import_session_id,ledger_revision_id::text,
ledger_content_hash,reconciliation_manifest_hash,quality_status,
analytics_version_set_json,analytics_version_set_hash,analysis_config_json,analysis_config_hash,logical_key,
publish_as_latest,session_deletion_generation,book_deletion_generation,retry_of_run_id,preparation_deadline_at,
created_at,status,progress_stage,failure_code,failure_retryable,updated_at,completed_at,version`

// Scan reads one row through the Scan of a row or of the current row. It does not validate the Run, and
// errors are returned as they are.
func Scan(scan func(destinations ...any) error) (domain.Run, error) {
	var run domain.Run
	var versionSet, config string
	var retryOf pgtype.Int8
	var failureCode pgtype.Text
	var retryable pgtype.Bool
	var completed *time.Time
	err := scan(
		&run.ID, &run.OwnerID, &run.BookID, &run.SessionID, &run.RevisionID,
		&run.LedgerContentHash, &run.ManifestHash, &run.QualityStatus,
		&versionSet, &run.VersionSetHash, &config, &run.ConfigHash, &run.LogicalKey,
		&run.PublishAsLatest, &run.SessionDeletionGeneration, &run.BookDeletionGeneration, &retryOf,
		&run.PreparationDeadline, &run.CreatedAt, &run.Status, &run.ProgressStage, &failureCode, &retryable,
		&run.UpdatedAt, &completed, &run.Version)
	if err != nil {
		return domain.Run{}, err
	}

	run.VersionSet, run.Config = []byte(versionSet), []byte(config)
	run.RetryOfRunID = retryOf.Int64
	run.PreparationDeadline = run.PreparationDeadline.UTC()
	run.CreatedAt, run.UpdatedAt = run.CreatedAt.UTC(), run.UpdatedAt.UTC()
	if completed != nil {
		at := completed.UTC()
		run.CompletedAt = &at
	}
	if failureCode.Valid {
		run.Failure = &domain.Failure{Code: failureCode.String, Retryable: retryable.Bool}
	}

	return run, nil
}
