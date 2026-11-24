package tradingrecord

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"net/http"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
)

type OwnerQueryVerificationKey struct {
	Issuer, KID string
	Public      *rsa.PublicKey
}

type OwnerQueryCaller struct {
	ID          string
	Credentials []string
	ReadAllowed bool
}

func (OwnerQueryCaller) String() string     { return "OwnerQueryCaller(redacted)" }
func (c OwnerQueryCaller) GoString() string { return c.String() }

type OwnerQueryAdmissionOptions struct {
	Keys                 []OwnerQueryVerificationKey
	Callers              []OwnerQueryCaller
	Now                  func() time.Time
	RequestTimeout       time.Duration
	MaxInFlight          int
	AuthorityEndpoint    string
	AuthorityRootCAs     *x509.CertPool
	AuthorityCredential  func(context.Context) (string, error)
	AuthorityTimeout     time.Duration
	AuthorityConnections int
}

func (OwnerQueryAdmissionOptions) String() string     { return "OwnerQueryAdmissionOptions(redacted)" }
func (o OwnerQueryAdmissionOptions) GoString() string { return o.String() }

// NewOwnerQueryAdmission prepares ingress and its owned authority client. It mounts no route.
// close is called after the owner has stopped admission and joined existing calls.
func NewOwnerQueryAdmission(o OwnerQueryAdmissionOptions,
	account func(context.Context, ownerquery.Request) (ownerquery.Account, error),
	book func(context.Context, ownerquery.Request) (ownerquery.Book, error),
) (owneradmission.Queries, func(), error) {
	return composition.NewOwnerAdmission(ownerAdmissionOptions(o, account, book))
}

// NewOwnerQueryHTTP prepares the two TLS metadata paths without changing Main or public Core routing.
func NewOwnerQueryHTTP(o OwnerQueryAdmissionOptions,
	account func(context.Context, ownerquery.Request) (ownerquery.Account, error),
	book func(context.Context, ownerquery.Request) (ownerquery.Book, error),
) (http.Handler, func(), error) {
	return composition.NewOwnerHTTP(ownerAdmissionOptions(o, account, book))
}

func ownerAdmissionOptions(o OwnerQueryAdmissionOptions,
	account func(context.Context, ownerquery.Request) (ownerquery.Account, error),
	book func(context.Context, ownerquery.Request) (ownerquery.Book, error),
) composition.OwnerAdmissionOptions {
	options := composition.OwnerAdmissionOptions{
		Now: o.Now, RequestTimeout: o.RequestTimeout, MaxInFlight: o.MaxInFlight,
		AuthorityEndpoint: o.AuthorityEndpoint, AuthorityRootCAs: o.AuthorityRootCAs,
		AuthorityCredential: o.AuthorityCredential, AuthorityTimeout: o.AuthorityTimeout,
		AuthorityConnections: o.AuthorityConnections, Account: account, Book: book,
	}
	for _, key := range o.Keys {
		options.Keys = append(options.Keys, composition.OwnerAdmissionKey{Issuer: key.Issuer, KID: key.KID, Public: key.Public})
	}
	for _, caller := range o.Callers {
		options.Callers = append(options.Callers, composition.OwnerAdmissionCaller{ID: caller.ID, Credentials: caller.Credentials, ReadAllowed: caller.ReadAllowed})
	}
	return options
}
