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
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importretry"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ledgerrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/delegation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/coreauthority"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ledgerread"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type OwnerAdmissionKey struct {
	Issuer, KID string
	Public      *rsa.PublicKey
}

type OwnerAdmissionCaller = delegation.Caller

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
	ObserveAuthorityFailure        func(owneradmission.AuthorityFailure)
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
	RetryImport                    importretry.Execute
	GetImportSession               importsession.Get
	ListImportSessions             importsession.List
	UploadArtifact                 importartifact.UploadSession
	ImportSessionListResponseBytes int
	Analysis                       bool
	MountAnalysis                  MountAnalysis

	GetLedgerRevision               ledgerrevision.Get
	ListLedgerRevisions             ledgerrevision.List
	LedgerRevisionListResponseBytes int
}

// AnalysisRoutes are the routes of the Analysis module, which serves them behind this gate.
type AnalysisRoutes interface {
	http.Handler
	Matches(*http.Request) bool
}

// MountAnalysis prepares the routes over the admission of their operations.
type MountAnalysis func(owneradmission.AnalysisAccess) (AnalysisRoutes, error)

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
	handler, err := openOwnerRoutes(gate, o)
	if err != nil {
		close()
		return nil, nil, err
	}

	return handler, close, nil
}

// ownerRoute is what serves the requests of one feature. No request matches two of them.
type ownerRoute struct {
	matches func(*http.Request) bool
	handler http.Handler
}

func openOwnerRoutes(gate *delegation.Gate, o OwnerAdmissionOptions) (http.Handler, error) {
	var routes []ownerRoute
	for _, open := range []func(*delegation.Gate, OwnerAdmissionOptions) ([]ownerRoute, error){
		openWriteRoutes, openImportRoute, openLedgerRoute, openAnalysisRoute,
	} {
		opened, err := open(gate, o)
		if err != nil {
			return nil, err
		}
		routes = append(routes, opened...)
	}

	// The reads also answer every request that no route matches.
	fallback, err := openReads(gate, o)
	if err != nil {
		return nil, err
	}
	if fallback == nil {
		if len(routes) == 0 {
			return nil, owneradmission.ErrConfig
		}
		fallback = http.HandlerFunc(serveUnmatched)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, route := range routes {
			if route.matches(r) {
				route.handler.ServeHTTP(w, r)
				return
			}
		}
		fallback.ServeHTTP(w, r)
	}), nil
}

// openWriteRoutes opens the selected creations and deletions, which serve one operation each.
func openWriteRoutes(gate *delegation.Gate, o OwnerAdmissionOptions) ([]ownerRoute, error) {
	var routes []ownerRoute
	for _, operation := range []struct {
		selected bool
		matches  func(*http.Request) bool
		open     func() (http.Handler, error)
	}{
		{o.CreateAccount != nil, account.MatchesCreate, func() (http.Handler, error) {
			return account.NewCreateHTTP(gate.CreateAccountInput, o.RequestTimeout), nil
		}},
		{o.CreateBook != nil, book.MatchesCreate, func() (http.Handler, error) {
			return book.NewCreateHTTP(gate.CreateBookInput, o.RequestTimeout), nil
		}},
		{o.DeleteBook != nil, deletion.MatchesBook, func() (http.Handler, error) {
			return deletion.NewBookHTTP(gate.DeleteBookInput, o.RequestTimeout)
		}},
		{o.DeleteAccount != nil, deletion.MatchesAccount, func() (http.Handler, error) {
			return deletion.NewAccountHTTP(gate.DeleteAccountInput, o.RequestTimeout)
		}},
		{o.DeleteArtifact != nil, deletion.MatchesRawArtifact, func() (http.Handler, error) {
			return deletion.NewRawArtifactHTTP(gate.DeleteArtifactInput, o.RequestTimeout)
		}},
		{o.DeleteImportSession != nil, deletion.MatchesSession, func() (http.Handler, error) {
			return deletion.NewSessionHTTP(gate.DeleteImportSessionInput, o.RequestTimeout)
		}},
	} {
		if !operation.selected {
			continue
		}
		handler, err := operation.open()
		if err != nil {
			return nil, err
		}
		routes = append(routes, ownerRoute{matches: operation.matches, handler: handler})
	}

	return routes, nil
}

// openImportRoute opens one handler for all selected Import operations.
func openImportRoute(gate *delegation.Gate, o OwnerAdmissionOptions) ([]ownerRoute, error) {
	inputs := importing.HTTPOptions{
		Timeout: o.RequestTimeout, ListMaxInFlight: o.MaxInFlight, ListMaxResponseBytes: o.ImportSessionListResponseBytes,
	}
	if o.CreateImport != nil {
		inputs.Create = gate.CreateImportInput
	}
	if o.ValidateImport != nil {
		inputs.Validate = gate.ValidateImportInput
	}
	if o.RetryImport != nil {
		inputs.Retry = gate.RetryImportInput
	}
	if o.GetImportSession != nil {
		inputs.Get = gate.GetImportSessionInput
	}
	if o.ListImportSessions != nil {
		inputs.List = gate.ListImportSessionsInput
	}
	if o.UploadArtifact != nil {
		inputs.Upload = gate.UploadImportArtifactInput
	}
	if inputs.Empty() {
		return nil, nil
	}

	imports, err := importing.NewHTTP(inputs)
	if err != nil {
		return nil, err
	}
	return []ownerRoute{{matches: imports.Matches, handler: imports}}, nil
}

// openLedgerRoute opens one handler for the selected ADR-103 reads.
func openLedgerRoute(gate *delegation.Gate, o OwnerAdmissionOptions) ([]ownerRoute, error) {
	inputs := ledgerread.HTTPOptions{Timeout: o.RequestTimeout}
	if o.GetLedgerRevision != nil {
		inputs.Get = gate.GetLedgerRevisionInput
	}
	if o.ListLedgerRevisions != nil {
		inputs.List = gate.ListLedgerRevisionsInput
		inputs.ListMaxInFlight, inputs.ListMaxResponseBytes = o.MaxInFlight, o.LedgerRevisionListResponseBytes
	}
	if inputs.Get == nil && inputs.List == nil {
		return nil, nil
	}

	revisions, err := ledgerread.NewHTTP(inputs)
	if err != nil {
		return nil, err
	}
	return []ownerRoute{{matches: revisions.Matches, handler: revisions}}, nil
}

func openAnalysisRoute(gate *delegation.Gate, o OwnerAdmissionOptions) ([]ownerRoute, error) {
	if o.MountAnalysis == nil {
		return nil, nil
	}
	analysis, err := o.MountAnalysis(gate.Analysis())
	if err != nil || analysis == nil {
		return nil, err
	}

	return []ownerRoute{{matches: analysis.Matches, handler: analysis}}, nil
}

// openReads returns no handler when no read is selected.
func openReads(gate *delegation.Gate, o OwnerAdmissionOptions) (http.Handler, error) {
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
	if inputs.Account == nil && inputs.ListAccounts == nil && inputs.ListBooks == nil {
		return nil, nil
	}

	return ownerread.NewHTTP(inputs)
}

// serveUnmatched answers as each route does for a request that is not its own.
func serveUnmatched(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusNotFound)
}

func prepareOwnerAdmission(o OwnerAdmissionOptions) (*delegation.Gate, func(), error) {
	if o.RequestTimeout <= 0 || o.AuthorityTimeout > o.RequestTimeout || len(o.Callers) > 64 {
		return nil, nil, owneradmission.ErrConfig
	}
	options := delegation.Options{
		Now: o.Now, Timeout: o.RequestTimeout, MaxInFlight: o.MaxInFlight,
		Account: o.Account, Book: o.Book, ListAccounts: o.ListAccounts, ListBooks: o.ListBooks, CreateAccount: o.CreateAccount, CreateBook: o.CreateBook, CreateImport: o.CreateImport, ValidateImport: o.ValidateImport, GetImportSession: o.GetImportSession,
		RetryImport:         o.RetryImport,
		ListImportSessions:  o.ListImportSessions,
		UploadArtifact:      o.UploadArtifact,
		GetLedgerRevision:   o.GetLedgerRevision,
		ListLedgerRevisions: o.ListLedgerRevisions,
		DeleteBook:          o.DeleteBook,
		DeleteAccount:       o.DeleteAccount,
		DeleteArtifact:      o.DeleteArtifact,
		DeleteImportSession: o.DeleteImportSession,
		Analysis:            o.Analysis || o.MountAnalysis != nil,
	}
	var forbidden []string
	for _, key := range o.Keys {
		options.Keys = append(options.Keys, delegation.Key{Issuer: key.Issuer, KID: key.KID, Public: key.Public})
	}
	for _, caller := range o.Callers {
		options.Callers = append(options.Callers, caller)
		forbidden = append(forbidden, caller.Credentials...)
	}
	client, err := coreauthority.New(coreauthority.Options{
		Endpoint: o.AuthorityEndpoint, RootCAs: o.AuthorityRootCAs,
		Credential: o.AuthorityCredential, ForbiddenCredentials: forbidden,
		Timeout: o.AuthorityTimeout, MaxConnections: o.AuthorityConnections,
		ObserveFailure: o.ObserveAuthorityFailure,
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
