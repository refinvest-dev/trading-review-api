package composition

import (
	"net/http"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	httpcreate "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/importsession"
)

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
	return httpcreate.NewCreate(gate.CreateImportInput, options.RequestTimeout), close, nil
}
