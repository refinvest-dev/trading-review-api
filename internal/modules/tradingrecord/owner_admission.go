package tradingrecord

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"net/http"
	"time"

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
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ledgerread"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type OwnerQueryVerificationKey struct {
	Issuer, KID string
	Public      *rsa.PublicKey
}

// OwnerQueryCaller is the caller the gate reads, with one flag for each operation.
type OwnerQueryCaller = composition.OwnerAdmissionCaller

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
	// ObserveAuthorityFailure is told about each authority check that ends without a decision, but not about a
	// denied Member or a canceled caller. It runs on the request goroutine; nil observes nothing.
	ObserveAuthorityFailure func(owneradmission.AuthorityFailure)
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

// NewBookDeletionAuthority prepares the ADR-094 authenticated in-process write.
func NewBookDeletionAuthority(o OwnerQueryAdmissionOptions, execute bookdelete.Execute) (owneradmission.DeleteBook, func(), error) {
	return composition.NewBookDeletionAuthority(ownerAdmissionOptions(o, nil, nil), execute)
}

// NewAccountDeletionHTTP prepares the isolated Account DELETE with the proposed
// authority profile. The caller drains requests before closing the authority client.
func NewAccountDeletionHTTP(options OwnerQueryAdmissionOptions, execute accountdelete.ExecuteAuthorized) (http.Handler, func(), error) {
	return composition.NewAccountDeletionHTTP(ownerAdmissionOptions(options, nil, nil), execute)
}

// NewSessionDeletionHTTP prepares the isolated ImportSession DELETE handler with
// its own authority client. It mounts no other route.
func NewSessionDeletionHTTP(options OwnerQueryAdmissionOptions, execute sessiondelete.ExecuteAuthorized) (http.Handler, func(), error) {
	return composition.NewSessionDeletionHTTP(ownerAdmissionOptions(options, nil, nil), execute)
}

// NewRawArtifactDeletionHTTP prepares the isolated Raw-only DELETE handler with
// the ADR-098 delegation profile. The caller drains requests before close.
func NewRawArtifactDeletionHTTP(options OwnerQueryAdmissionOptions, execute artifactdelete.ExecuteAuthorized) (http.Handler, func(), error) {
	return composition.NewRawArtifactDeletionHTTP(ownerAdmissionOptions(options, nil, nil), execute)
}

// NewAnalysisAccess prepares the admission of the ADR-102 and ADR-106 operations with its own authority
// client. It mounts no route; close is called after the caller has stopped and joined requests.
func NewAnalysisAccess(options OwnerQueryAdmissionOptions) (owneradmission.AnalysisAccess, func(), error) {
	return composition.NewAnalysisAccess(ownerAdmissionOptions(options, nil, nil))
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
		AuthorityConnections: o.AuthorityConnections, ObserveAuthorityFailure: o.ObserveAuthorityFailure,
		Account: account, Book: book,
	}
	for _, key := range o.Keys {
		options.Keys = append(options.Keys, composition.OwnerAdmissionKey{Issuer: key.Issuer, KID: key.KID, Public: key.Public})
	}
	options.Callers = append(options.Callers, o.Callers...)
	return options
}

// NewAccountListAdmission borrows the module pool/Runner and prepares only the ADR-087 list capability.
// It performs current authority per request and exposes no raw owner override.
func (m *Module) NewAccountListAdmission(runner *database.Runner, options OwnerQueryAdmissionOptions) (owneradmission.AccountLister, func(), error) {
	if m == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	return composition.NewAccountListAdmission(m.pool, runner, ownerAdmissionOptions(options, nil, nil))
}

// NewAccountListHTTP prepares the TLS list handler; it does not change Main or Core routing.
// The owner calls close after stopping admission and joining its requests. The pool remains borrowed.
func (m *Module) NewAccountListHTTP(runner *database.Runner, options OwnerQueryAdmissionOptions) (http.Handler, func(), error) {
	if m == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	return composition.NewAccountListHTTP(m.pool, runner, ownerAdmissionOptions(options, nil, nil))
}

// NewAccountCreateHTTP prepares only the ADR-089 internal POST. The owner stops
// and joins requests before close. The database pool and Runner are borrowed.
func (m *Module) NewAccountCreateHTTP(
	runner *database.Runner,
	options OwnerQueryAdmissionOptions,
	nextID func(context.Context) (int64, error),
) (http.Handler, func(), error) {
	if m == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	return composition.NewAccountCreateHTTP(m.pool, runner, ownerAdmissionOptions(options, nil, nil), nextID)
}

// NewBookCreateHTTP prepares the ADR-090 internal POST. The owner drains requests
// before close. The database pool and Runner remain borrowed.
func (m *Module) NewBookCreateHTTP(
	runner *database.Runner,
	options OwnerQueryAdmissionOptions,
	nextID func(context.Context) (int64, error),
) (http.Handler, func(), error) {
	if m == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	return composition.NewBookCreateHTTP(m.pool, runner, ownerAdmissionOptions(options, nil, nil), nextID)
}

// OwnerListSelection identifies the lists and LedgerRevision reads selected for Main.
type OwnerListSelection struct {
	Accounts                    bool
	Books                       bool
	ImportSessionsResponseBytes int // zero leaves this route unmounted

	LedgerRevision               bool // the single read
	LedgerRevisionsResponseBytes int  // zero leaves this route unmounted
}

type (
	// AnalysisRoutes are the routes of the Analysis module, which serves them behind the gate of this module.
	AnalysisRoutes = composition.AnalysisRoutes
	// MountAnalysis prepares the routes over the admission of their operations.
	MountAnalysis = composition.MountAnalysis
)

// NewOwnerRuntimeHTTP combines the selected operations in one admission gate.
// Only explicit creation dependencies select write paths. The pool and Runner are borrowed.
func (m *Module) NewOwnerRuntimeHTTP(
	runner *database.Runner, options OwnerQueryAdmissionOptions,
	account func(context.Context, ownerquery.Request) (ownerquery.Account, error),
	book func(context.Context, ownerquery.Request) (ownerquery.Book, error),
	lists OwnerListSelection, nextAccountID, nextBookID func(context.Context) (int64, error),
	importSessionGet bool, importCreation *importing.AdmissionOptions, upload importartifact.UploadSession,
	deleteBook bookdelete.Execute, deleteAccount accountdelete.ExecuteAuthorized,
	deleteArtifact artifactdelete.ExecuteAuthorized, validateImport importvalidate.Execute, retryImport importretry.Execute,
	deleteSession sessiondelete.ExecuteAuthorized, mountAnalysis MountAnalysis,
) (http.Handler, func(), error) {
	if m == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	admission := ownerAdmissionOptions(options, account, book)
	admission.UploadArtifact = upload
	admission.DeleteBook = deleteBook
	admission.DeleteAccount = deleteAccount
	admission.DeleteArtifact = deleteArtifact
	admission.DeleteImportSession = deleteSession
	admission.ValidateImport = validateImport
	admission.RetryImport = retryImport
	admission.MountAnalysis = mountAnalysis
	if lists.ImportSessionsResponseBytes != 0 {
		if err := m.bindImportSessionList(runner, &admission, lists.ImportSessionsResponseBytes); err != nil {
			return nil, nil, err
		}
	}
	if err := m.bindLedgerReads(runner, &admission, lists); err != nil {
		return nil, nil, err
	}
	if importSessionGet {
		get, err := importing.NewSessionQuery(m.pool, runner, options.Now)
		if err != nil {
			return nil, nil, owneradmission.ErrConfig
		}
		admission.GetImportSession = get
	}

	if importCreation != nil {
		create, err := importing.NewAdmission(m.pool, runner, *importCreation)
		if err != nil {
			return nil, nil, owneradmission.ErrConfig
		}
		admission.CreateImport = create
	}
	return composition.NewOwnerHTTPWithStore(m.pool, runner, admission,
		lists.Accounts, lists.Books, nextAccountID, nextBookID)
}

// NewBookListAdmission borrows the pool/Runner and prepares only the ADR-088 Book list.
func (m *Module) NewBookListAdmission(
	runner *database.Runner,
	options OwnerQueryAdmissionOptions,
) (owneradmission.BookLister, func(), error) {
	if m == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	return composition.NewBookListAdmission(m.pool, runner, ownerAdmissionOptions(options, nil, nil))
}

// NewBookListHTTP prepares a Book-list-only handler, without mounting Main or Core routes.
// Its owner stops and joins requests before close; the PostgreSQL pool remains borrowed.
func (m *Module) NewBookListHTTP(
	runner *database.Runner,
	options OwnerQueryAdmissionOptions,
) (http.Handler, func(), error) {
	if m == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	return composition.NewBookListHTTP(m.pool, runner, ownerAdmissionOptions(options, nil, nil))
}

// NewImportCreateHTTP prepares the standalone ADR-091 internal POST.
// The owner drains its requests before calling close. Pool and Runner are borrowed.
func (m *Module) NewImportCreateHTTP(
	runner *database.Runner, admission OwnerQueryAdmissionOptions, creation importing.AdmissionOptions,
) (http.Handler, func(), error) {
	if m == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	admit, err := importing.NewAdmission(m.pool, runner, creation)
	if err != nil {
		return nil, nil, owneradmission.ErrConfig
	}
	return composition.NewImportCreateHTTP(ownerAdmissionOptions(admission, nil, nil), admit)
}

// NewImportArtifactUploadHTTP prepares an isolated ADR-095 upload handler.
// Admission MaxInFlight bounds concurrent multipart buffers. The owner must
// stop admission and join all requests before closing the handler.
func (m *Module) NewImportArtifactUploadHTTP(
	runner *database.Runner, admission OwnerQueryAdmissionOptions, options importing.LocalUploadOptions,
) (http.Handler, func() error, error) {
	if m == nil {
		return nil, nil, importartifact.ErrUnavailable
	}
	return composition.NewImportArtifactUploadHTTP(m.pool, runner, ownerAdmissionOptions(admission, nil, nil), options)
}

// NewImportSessionListHTTP prepares the list handler with an explicit response
// budget. The caller owns route mounting and request drain.
func (m *Module) NewImportSessionListHTTP(
	runner *database.Runner, options OwnerQueryAdmissionOptions, responseBytes int,
) (http.Handler, func(), error) {
	admission := ownerAdmissionOptions(options, nil, nil)
	if err := m.bindImportSessionList(runner, &admission, responseBytes); err != nil {
		return nil, nil, err
	}
	return composition.NewOwnerHTTP(admission)
}

func (m *Module) bindImportSessionList(runner *database.Runner, admission *composition.OwnerAdmissionOptions, responseBytes int) error {
	if m == nil || responseBytes <= 0 || responseBytes > importing.MaxSessionListResponseBytes {
		return owneradmission.ErrConfig
	}
	list, err := importing.NewSessionList(m.pool, runner, admission.Now)
	if err != nil {
		return owneradmission.ErrConfig
	}

	admission.ListImportSessions = list
	admission.ImportSessionListResponseBytes = responseBytes
	return nil
}

func (m *Module) bindLedgerReads(runner *database.Runner, admission *composition.OwnerAdmissionOptions, selected OwnerListSelection) error {
	if !selected.LedgerRevision && selected.LedgerRevisionsResponseBytes == 0 {
		return nil
	}
	if selected.LedgerRevisionsResponseBytes < 0 || selected.LedgerRevisionsResponseBytes > ledgerread.MaxListResponseBytes {
		return owneradmission.ErrConfig
	}
	get, list, err := ledgerread.New(m.pool, runner)
	if err != nil {
		return owneradmission.ErrConfig
	}

	if selected.LedgerRevision {
		admission.GetLedgerRevision = get
	}
	if selected.LedgerRevisionsResponseBytes > 0 {
		admission.ListLedgerRevisions = list
		admission.LedgerRevisionListResponseBytes = selected.LedgerRevisionsResponseBytes
	}
	return nil
}
