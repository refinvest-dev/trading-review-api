package composition

import (
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func NewImportArtifactUploadHTTP(
	pool *pgxpool.Pool, runner *database.Runner, admission OwnerAdmissionOptions, options importing.LocalUploadOptions,
) (http.Handler, func() error, error) {
	local, err := importing.NewLocalUploader(pool, runner, options)
	if err != nil {
		return nil, nil, err
	}

	admission.UploadArtifact = local.UploadSession
	for i, caller := range admission.Callers {
		admission.Callers[i] = OwnerAdmissionCaller{
			ID: caller.ID, Credentials: caller.Credentials, UploadArtifactAllowed: caller.UploadArtifactAllowed,
		}
	}
	gate, close, err := prepareOwnerAdmission(admission)
	if err != nil {
		_ = local.Close()
		return nil, nil, owneradmission.ErrConfig
	}
	handler, err := importing.NewHTTP(importing.HTTPOptions{Timeout: admission.RequestTimeout, Upload: gate.UploadImportArtifactInput})
	if err != nil {
		close()
		_ = local.Close()
		return nil, nil, err
	}
	return handler, func() error {
		close()
		return local.Close()
	}, nil
}

func NewImportCreateHTTP(options OwnerAdmissionOptions, admit command.Admit) (http.Handler, func(), error) {
	if admit == nil {
		return nil, nil, owneradmission.ErrConfig
	}

	options.Account, options.Book, options.ListAccounts, options.ListBooks = nil, nil, nil, nil
	options.CreateAccount, options.CreateBook = nil, nil
	options.CreateImport = admit
	for i := range options.Callers {
		caller := &options.Callers[i]
		caller.ReadAllowed, caller.ListAccountsAllowed, caller.ListBooksAllowed = false, false, false
		caller.CreateAccountAllowed, caller.CreateBookAllowed, caller.GetImportSessionAllowed = false, false, false
	}

	gate, close, err := prepareOwnerAdmission(options)
	if err != nil {
		return nil, nil, err
	}
	handler, err := importing.NewHTTP(importing.HTTPOptions{Timeout: options.RequestTimeout, Create: gate.CreateImportInput})
	if err != nil {
		close()
		return nil, nil, err
	}
	return handler, close, nil
}
