package bootstrap

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	analysisadmission "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importretry"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
)

// NewAuthenticatedOwnerQueries prepares the two reads; Main/HTTP mounting and secret provisioning are separate.
// Pool/Runner are borrowed. The owner drains/joins calls before close and pool shutdown.
func NewAuthenticatedOwnerQueries(pool *pgxpool.Pool, runner *database.Runner, options tradingrecord.OwnerQueryAdmissionOptions) (owneradmission.Queries, func(), error) {
	queries, err := NewOwnerQueries(pool, runner)
	if err != nil {
		return nil, nil, owneradmission.ErrConfig
	}
	return tradingrecord.NewOwnerQueryAdmission(options, queries.Account, queries.Book)
}

// NewOwnerQueryHTTP borrows pool/Runner and owns the prepared authority client's cleanup.
// The caller drains/joins HTTP requests before close; Main and TLS listener activation are separate.
func NewOwnerQueryHTTP(pool *pgxpool.Pool, runner *database.Runner, options tradingrecord.OwnerQueryAdmissionOptions) (http.Handler, func(), error) {
	queries, err := NewOwnerQueries(pool, runner)
	if err != nil {
		return nil, nil, owneradmission.ErrConfig
	}
	return tradingrecord.NewOwnerQueryHTTP(options, queries.Account, queries.Book)
}

// analysisRuntime is what the selected analysis operations need besides the trust file.
type analysisRuntime struct {
	admission config.AnalysisAdmission // for analysisAdmissionEnabled
	snapshot  *database.Runner         // REPEATABLE READ, for analysisReadEnabled
}

// logAuthorityFailure tells apart the failures that the caller sees as one unavailable authority.
func logAuthorityFailure(logger *slog.Logger, failure owneradmission.AuthorityFailure) {
	attributes := []any{"code", "authority_check_failed", "stage", string(failure.Stage)}
	if failure.OSErrorCode != 0 {
		attributes = append(attributes, "os_error_code", failure.OSErrorCode)
	}
	if failure.HTTPStatus != 0 {
		attributes = append(attributes, "http_status", failure.HTTPStatus)
	}
	logger.Warn("authority_check", append(attributes, "elapsed_ms", failure.Elapsed.Milliseconds())...)
}

// newOwnerRuntimeHTTP uses one Gate, authority client and in-flight window for the selected operations.
func newOwnerRuntimeHTTP(
	startup context.Context, pool *pgxpool.Pool, runner *database.Runner, selection ownerRuntime, pins config.ImportPins,
	analysis analysisRuntime, logger *slog.Logger,
) (http.Handler, func(), error) {
	if !selection.hasRoute() {
		return nil, nil, owneradmission.ErrConfig
	}

	var account func(context.Context, ownerquery.Request) (ownerquery.Account, error)
	var book func(context.Context, ownerquery.Request) (ownerquery.Book, error)
	if selection.metadataEnabled {
		queries, err := NewOwnerQueries(pool, runner)
		if err != nil {
			return nil, nil, owneradmission.ErrConfig
		}
		account, book = queries.Account, queries.Book
	}

	records, err := tradingrecord.New(pool)
	if err != nil {
		return nil, nil, owneradmission.ErrConfig
	}
	var nextAccountID, nextBookID func(context.Context) (int64, error)
	var deleteBook bookdelete.Execute
	var deleteAccount accountdelete.ExecuteAuthorized
	var deleteArtifact artifactdelete.ExecuteAuthorized
	var deleteSession sessiondelete.ExecuteAuthorized
	var validateImport importvalidate.Execute
	var retryImport importretry.Execute
	var importAdmission *importing.AdmissionOptions
	var upload importartifact.UploadCapabilities
	var admitAnalysis analysisadmission.Admit
	if selection.importValidateEnabled {
		validateImport, retryImport, err = prepareImportValidateRuntime(startup, pool, runner, selection, pins)
		if err != nil {
			return nil, nil, err
		}
	}
	if selection.allocatesID() {
		allocator, err := identity.NewSnowflake(pool, runner, selection.snowflakeNode, selection.snowflakeTimeout)
		if err != nil {
			return nil, nil, err
		}
		if selection.accountCreateEnabled {
			nextAccountID = allocator.Next
		}
		if selection.bookCreateEnabled {
			nextBookID = allocator.Next
		}
		if selection.bookDeleteEnabled {
			deleteBook, err = newBookDeletionExecute(pool, runner, allocator.Next)
			if err != nil {
				return nil, nil, err
			}
		}
		if selection.accountDeleteEnabled {
			deleteAccount, err = newAccountDeletionExecute(pool, runner, allocator.Next)
			if err != nil {
				return nil, nil, err
			}
		}
		if selection.artifactDeleteEnabled {
			deleteArtifact, err = newRawArtifactDeletionExecute(pool, runner, allocator.Next)
			if err != nil {
				return nil, nil, err
			}
		}
		if selection.sessionDeleteEnabled {
			deleteSession, err = newSessionDeletionExecute(pool, runner, allocator.Next)
			if err != nil {
				return nil, nil, err
			}
		}
		if selection.importCreateEnabled {
			importAdmission, err = prepareImportCreateRuntime(startup, selection, pins, allocator.Next)
			if err != nil {
				return nil, nil, err
			}
		}
		if selection.analysisAdmitEnabled {
			admitAnalysis, err = NewAnalysisAdmission(pool, runner, analysis.admission, allocator.Next)
			if err != nil {
				return nil, nil, err
			}
		}
		if selection.importUploadEnabled {
			upload, err = prepareImportUploadRuntime(startup, pool, runner, selection.importUpload, selection.admission.MaxInFlight, allocator.Next, func(error) {
				logger.Error("import_upload_cleanup", "code", "upload_cleanup_failed")
			})
			if err != nil {
				return nil, nil, err
			}
		}
	}
	var mountAnalysis tradingrecord.MountAnalysis
	if selection.analysisReadEnabled {
		mountAnalysis = func(access owneradmission.AnalysisAccess) (tradingrecord.AnalysisRoutes, error) {
			return newAnalysisRoutes(pool, analysis.snapshot, selection.admission.RequestTimeout, admitAnalysis, access)
		}
	}
	admission := selection.admission
	admission.ObserveAuthorityFailure = func(failure owneradmission.AuthorityFailure) {
		logAuthorityFailure(logger, failure)
	}
	handler, closeAdmission, err := records.NewOwnerRuntimeHTTP(runner, admission, account, book, tradingrecord.OwnerListSelection{
		Accounts:                    selection.accountListEnabled,
		Books:                       selection.bookListEnabled,
		ImportSessionsResponseBytes: selection.importSessionListBytes,

		LedgerRevision:               selection.ledgerRevisionGetEnabled,
		LedgerRevisionsResponseBytes: selection.ledgerRevisionListBytes,
	}, nextAccountID, nextBookID, selection.importSessionGetEnabled, importAdmission, upload.UploadSession, deleteBook, deleteAccount, deleteArtifact, validateImport, retryImport, deleteSession, mountAnalysis)
	closeUpload := func() {
		if upload.Close != nil {
			if err := upload.Close(); err != nil {
				logger.Error("import_upload_cleanup", "code", "upload_storage_close_failed")
			}
		}
	}
	if err != nil {
		closeUpload()
		return nil, nil, err
	}

	return handler, func() {
		closeAdmission()
		closeUpload()
	}, nil
}
