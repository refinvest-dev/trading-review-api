package composition

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"net/http"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/delegation"
	ownerhttp "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/coreauthority"
)

type OwnerAdmissionKey struct {
	Issuer, KID string
	Public      *rsa.PublicKey
}

type OwnerAdmissionCaller struct {
	ID                  string
	Credentials         []string
	ReadAllowed         bool
	ListAccountsAllowed bool
	ListBooksAllowed    bool
}

type OwnerAdmissionOptions struct {
	Keys                 []OwnerAdmissionKey
	Callers              []OwnerAdmissionCaller
	Now                  func() time.Time
	RequestTimeout       time.Duration
	MaxInFlight          int
	AuthorityEndpoint    string
	AuthorityRootCAs     *x509.CertPool
	AuthorityCredential  func(context.Context) (string, error)
	AuthorityTimeout     time.Duration
	AuthorityConnections int
	Account              func(context.Context, ownerquery.Request) (ownerquery.Account, error)
	Book                 func(context.Context, ownerquery.Request) (ownerquery.Book, error)
	ListAccounts         func(context.Context, ownerquery.ListAccountsQuery) (ownerquery.AccountPage, error)
	ListBooks            func(context.Context, ownerquery.ListBooksQuery) (ownerquery.BookPage, error)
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
	inputs := ownerhttp.Options{Timeout: o.RequestTimeout}
	if o.Account != nil {
		inputs.Account, inputs.Book = gate.AccountInput, gate.BookInput
	}
	if o.ListAccounts != nil {
		inputs.ListAccounts = gate.ListAccountsInput
	}
	if o.ListBooks != nil {
		inputs.ListBooks = gate.ListBooksInput
	}
	handler, err := ownerhttp.New(inputs)
	if err != nil {
		close()
		return nil, nil, err
	}
	return handler, close, nil
}

func prepareOwnerAdmission(o OwnerAdmissionOptions) (*delegation.Gate, func(), error) {
	if o.RequestTimeout <= 0 || o.AuthorityTimeout > o.RequestTimeout || len(o.Callers) > 64 {
		return nil, nil, owneradmission.ErrConfig
	}
	options := delegation.Options{
		Now: o.Now, Timeout: o.RequestTimeout, MaxInFlight: o.MaxInFlight,
		Account: o.Account, Book: o.Book, ListAccounts: o.ListAccounts, ListBooks: o.ListBooks,
	}
	var forbidden []string
	for _, key := range o.Keys {
		options.Keys = append(options.Keys, delegation.Key{Issuer: key.Issuer, KID: key.KID, Public: key.Public})
	}
	for _, caller := range o.Callers {
		options.Callers = append(options.Callers, delegation.Caller{
			ID: caller.ID, Credentials: caller.Credentials,
			ReadAllowed:         caller.ReadAllowed,
			ListAccountsAllowed: caller.ListAccountsAllowed,
			ListBooksAllowed:    caller.ListBooksAllowed,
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
