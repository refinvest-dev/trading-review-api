// Package composition connects module implementations; business code consumes ports and contracts.
package composition

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/delegation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/coreauthority"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type OwnerAdmissionKey struct {
	Issuer, KID string
	Public      *rsa.PublicKey
}

type OwnerAdmissionCaller struct {
	ID                         string
	Credentials                []string
	ReadAllowed                bool
	ListAccountsAllowed        bool
	ListBooksAllowed           bool
	CreateAccountAllowed       bool
	CreateBookAllowed          bool
	DeleteBookAllowed          bool
	DeleteAccountAllowed       bool
	DeleteArtifactAllowed      bool
	DeleteImportSessionAllowed bool
	CreateImportAllowed        bool
	ValidateImportAllowed      bool
	GetImportSessionAllowed    bool
	ListImportSessionsAllowed  bool
	UploadArtifactAllowed      bool
	AdmitAnalysisAllowed       bool
	GetAnalysisRunAllowed      bool
	ListAnalysisRunsAllowed    bool
	GetAnalysisReviewAllowed   bool
	GetAnalysisMetricAllowed   bool
	ListAnalysisUnitsAllowed   bool
	GetAnalysisUnitAllowed     bool
}

type OwnerAdmissionOptions struct {
	Keys                           []OwnerAdmissionKey
	Callers                        []OwnerAdmissionCaller
	Now                            func() time.Time
	RequestTimeout                 time.Duration
	MaxInFlight                    int
	AuthorityEndpoint              string
	AuthorityRootCAs               *x509.CertPool
	AuthorityCredential            func(context.Context) (string, error)
	AuthorityTimeout               time.Duration
	AuthorityConnections           int
	Account                        func(context.Context, ownerquery.Request) (ownerquery.Account, error)
	Book                           func(context.Context, ownerquery.Request) (ownerquery.Book, error)
	ListAccounts                   func(context.Context, ownerquery.ListAccountsQuery) (ownerquery.AccountPage, error)
	ListBooks                      func(context.Context, ownerquery.ListBooksQuery) (ownerquery.BookPage, error)
	CreateAccount                  func(context.Context, accountcreate.Command, int64) (accountcreate.Result, error)
	CreateBook                     func(context.Context, bookcreate.Command, int64) (bookcreate.Result, error)
	DeleteBook                     bookdelete.Execute
	DeleteAccount                  accountdelete.ExecuteAuthorized
	DeleteArtifact                 artifactdelete.ExecuteAuthorized
	DeleteImportSession            sessiondelete.ExecuteAuthorized
	CreateImport                   importcreate.Admit
	ValidateImport                 importvalidate.Execute
	GetImportSession               importsession.Get
	ListImportSessions             importsession.List
	UploadArtifact                 importartifact.UploadSession
	ImportSessionListResponseBytes int
	Analysis                       bool
}

func NewOwnerAdmission(o OwnerAdmissionOptions) (owneradmission.Queries, func(), error) {
	gate, close, err := prepareOwnerAdmission(o)
	if err != nil {
		return nil, nil, err
	}
	return gate, close, nil
}

func NewOwnerHTTP(o OwnerAdmissionOptions) (http.Handler, func(), error) {
	gate, close, err := prepareOwnerAdmission(o)
	if err != nil {
		return nil, nil, err
	}
	var createAccount, createBook, fallback http.Handler
	var deleteBook, deleteAccount, deleteArtifact, deleteSession http.Handler
	var imports *importing.HTTPHandler
	if o.CreateAccount != nil {
		createAccount = account.NewCreateHTTP(gate.CreateAccountInput, o.RequestTimeout)
		fallback = createAccount
	}
	if o.CreateBook != nil {
		createBook = book.NewCreateHTTP(gate.CreateBookInput, o.RequestTimeout)
		if fallback == nil {
			fallback = createBook
		}
	}
	if o.DeleteBook != nil {
		deleteBook, err = deletion.NewBookHTTP(gate.DeleteBookInput, o.RequestTimeout)
		if err != nil {
			close()
			return nil, nil, err
		}
		if fallback == nil {
			fallback = deleteBook
		}
	}

	if o.DeleteAccount != nil {
		deleteAccount, err = deletion.NewAccountHTTP(gate.DeleteAccountInput, o.RequestTimeout)
		if err != nil {
			close()
			return nil, nil, err
		}
		if fallback == nil {
			fallback = deleteAccount
		}
	}

	if o.DeleteArtifact != nil {
		deleteArtifact, err = deletion.NewRawArtifactHTTP(gate.DeleteArtifactInput, o.RequestTimeout)
		if err != nil {
			close()
			return nil, nil, err
		}
		if fallback == nil {
			fallback = deleteArtifact
		}
	}

	if o.DeleteImportSession != nil {
		deleteSession, err = deletion.NewSessionHTTP(gate.DeleteImportSessionInput, o.RequestTimeout)
		if err != nil {
			close()
			return nil, nil, err
		}
		if fallback == nil {
			fallback = deleteSession
		}
	}

	importInputs := importing.HTTPOptions{
		Timeout: o.RequestTimeout, ListMaxInFlight: o.MaxInFlight, ListMaxResponseBytes: o.ImportSessionListResponseBytes,
	}
	if o.CreateImport != nil {
		importInputs.Create = gate.CreateImportInput
	}
	if o.ValidateImport != nil {
		importInputs.Validate = gate.ValidateImportInput
	}
	if o.GetImportSession != nil {
		importInputs.Get = gate.GetImportSessionInput
	}
	if o.ListImportSessions != nil {
		importInputs.List = gate.ListImportSessionsInput
	}
	if o.UploadArtifact != nil {
		importInputs.Upload = gate.UploadImportArtifactInput
	}
	if !importInputs.Empty() {
		imports, err = importing.NewHTTP(importInputs)
		if err != nil {
			close()
			return nil, nil, err
		}
		if fallback == nil {
			fallback = imports
		}
	}

	inputs := ownerread.HTTPOptions{Timeout: o.RequestTimeout}
	if o.Account != nil {
		inputs.Account, inputs.Book = gate.AccountInput, gate.BookInput
	}
	if o.ListAccounts != nil {
		inputs.ListAccounts = gate.ListAccountsInput
	}
	if o.ListBooks != nil {
		inputs.ListBooks = gate.ListBooksInput
	}
	if inputs.Account != nil || inputs.ListAccounts != nil || inputs.ListBooks != nil {
		fallback, err = ownerread.NewHTTP(inputs)
		if err != nil {
			close()
			return nil, nil, err
		}
	}
	if fallback == nil {
		close()
		return nil, nil, owneradmission.ErrConfig
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case createAccount != nil && account.MatchesCreate(r):
			createAccount.ServeHTTP(w, r)
		case createBook != nil && book.MatchesCreate(r):
			createBook.ServeHTTP(w, r)
		case deleteBook != nil && deletion.MatchesBook(r):
			deleteBook.ServeHTTP(w, r)
		case deleteAccount != nil && deletion.MatchesAccount(r):
			deleteAccount.ServeHTTP(w, r)
		case deleteArtifact != nil && deletion.MatchesRawArtifact(r):
			deleteArtifact.ServeHTTP(w, r)
		case deleteSession != nil && deletion.MatchesSession(r):
			deleteSession.ServeHTTP(w, r)
		case imports != nil && imports.Matches(r):
			imports.ServeHTTP(w, r)
		default:
			fallback.ServeHTTP(w, r)
		}
	}), close, nil
}

func prepareOwnerAdmission(o OwnerAdmissionOptions) (*delegation.Gate, func(), error) {
	if o.RequestTimeout <= 0 || o.AuthorityTimeout > o.RequestTimeout || len(o.Callers) > 64 {
		return nil, nil, owneradmission.ErrConfig
	}
	options := delegation.Options{
		Now: o.Now, Timeout: o.RequestTimeout, MaxInFlight: o.MaxInFlight,
		Account: o.Account, Book: o.Book, ListAccounts: o.ListAccounts, ListBooks: o.ListBooks, CreateAccount: o.CreateAccount, CreateBook: o.CreateBook, CreateImport: o.CreateImport, ValidateImport: o.ValidateImport, GetImportSession: o.GetImportSession,
		ListImportSessions:  o.ListImportSessions,
		UploadArtifact:      o.UploadArtifact,
		DeleteBook:          o.DeleteBook,
		DeleteAccount:       o.DeleteAccount,
		DeleteArtifact:      o.DeleteArtifact,
		DeleteImportSession: o.DeleteImportSession,
		Analysis:            o.Analysis,
	}
	var forbidden []string
	for _, key := range o.Keys {
		options.Keys = append(options.Keys, delegation.Key{Issuer: key.Issuer, KID: key.KID, Public: key.Public})
	}
	for _, caller := range o.Callers {
		options.Callers = append(options.Callers, delegation.Caller{
			ID: caller.ID, Credentials: caller.Credentials,
			ReadAllowed:                caller.ReadAllowed,
			ListAccountsAllowed:        caller.ListAccountsAllowed,
			ListBooksAllowed:           caller.ListBooksAllowed,
			CreateAccountAllowed:       caller.CreateAccountAllowed,
			CreateBookAllowed:          caller.CreateBookAllowed,
			DeleteBookAllowed:          caller.DeleteBookAllowed,
			DeleteAccountAllowed:       caller.DeleteAccountAllowed,
			DeleteArtifactAllowed:      caller.DeleteArtifactAllowed,
			DeleteImportSessionAllowed: caller.DeleteImportSessionAllowed,
			CreateImportAllowed:        caller.CreateImportAllowed,
			ValidateImportAllowed:      caller.ValidateImportAllowed,
			GetImportSessionAllowed:    caller.GetImportSessionAllowed,
			ListImportSessionsAllowed:  caller.ListImportSessionsAllowed,
			UploadArtifactAllowed:      caller.UploadArtifactAllowed,
			AdmitAnalysisAllowed:       caller.AdmitAnalysisAllowed,
			GetAnalysisRunAllowed:      caller.GetAnalysisRunAllowed,
			ListAnalysisRunsAllowed:    caller.ListAnalysisRunsAllowed,
			GetAnalysisReviewAllowed:   caller.GetAnalysisReviewAllowed,
			GetAnalysisMetricAllowed:   caller.GetAnalysisMetricAllowed,
			ListAnalysisUnitsAllowed:   caller.ListAnalysisUnitsAllowed,
			GetAnalysisUnitAllowed:     caller.GetAnalysisUnitAllowed,
		})
		forbidden = append(forbidden, caller.Credentials...)
	}
	client, err := coreauthority.New(coreauthority.Options{
		Endpoint: o.AuthorityEndpoint, RootCAs: o.AuthorityRootCAs,
		Credential: o.AuthorityCredential, ForbiddenCredentials: forbidden,
		Timeout: o.AuthorityTimeout, MaxConnections: o.AuthorityConnections,
	})
	if err != nil {
		return nil, nil, owneradmission.ErrConfig
	}
	options.Check = client.Check
	gate, err := delegation.New(options)
	if err != nil {
		client.Close()
		return nil, nil, owneradmission.ErrConfig
	}
	return gate, func() {
		gate.Close()
		client.Close()
	}, nil
}

func NewOwnerHTTPWithStore(
	pool *pgxpool.Pool, runner *database.Runner, options OwnerAdmissionOptions, accountList, bookList bool,
	nextAccountID, nextBookID func(context.Context) (int64, error),
) (http.Handler, func(), error) {
	if pool == nil || runner == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	if accountList {
		var err error
		options, err = accountListAdmissionOptions(pool, runner, options)
		if err != nil {
			return nil, nil, err
		}
	}

	if bookList {
		var err error
		options, err = bookListAdmissionOptions(pool, runner, options)
		if err != nil {
			return nil, nil, err
		}
	}

	if nextAccountID != nil {
		options = accountCreateAdmissionOptions(pool, runner, options, nextAccountID)
	}

	if nextBookID != nil {
		options = bookCreateAdmissionOptions(pool, runner, options, nextBookID)
	}

	return NewOwnerHTTP(options)
}
