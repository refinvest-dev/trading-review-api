package delegation

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"math/big"
	"regexp"
	"sync/atomic"
	"time"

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
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

type Gate struct {
	keys               map[keyID]*rsa.PublicKey
	callers            []credential
	check              authority.Check
	now                func() time.Time
	account            func(context.Context, ownerquery.Request) (ownerquery.Account, error)
	book               func(context.Context, ownerquery.Request) (ownerquery.Book, error)
	listAccounts       func(context.Context, ownerquery.ListAccountsQuery) (ownerquery.AccountPage, error)
	listBooks          func(context.Context, ownerquery.ListBooksQuery) (ownerquery.BookPage, error)
	createAccount      func(context.Context, accountcreate.Command, int64) (accountcreate.Result, error)
	createBook         func(context.Context, bookcreate.Command, int64) (bookcreate.Result, error)
	deleteBook         bookdelete.Execute
	deleteAccount      accountdelete.ExecuteAuthorized
	deleteArtifact     artifactdelete.ExecuteAuthorized
	deleteSession      sessiondelete.ExecuteAuthorized
	createImport       importcreate.Admit
	validateImport     importvalidate.Execute
	retryImport        importretry.Execute
	getImportSession   importsession.Get
	listImportSessions importsession.List
	uploadArtifact     importartifact.UploadSession
	budget             time.Duration
	slots              chan struct{}
	closed             atomic.Bool

	getLedgerRevision   ledgerrevision.Get
	listLedgerRevisions ledgerrevision.List
}

type Key struct {
	Issuer, KID string
	Public      *rsa.PublicKey
}

// Caller names a service, its credentials and the operations that it may ask for.
type Caller struct {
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
	RetryImportAllowed         bool
	GetImportSessionAllowed    bool
	ListImportSessionsAllowed  bool
	UploadArtifactAllowed      bool
	GetLedgerRevisionAllowed   bool
	ListLedgerRevisionsAllowed bool
	AdmitAnalysisAllowed       bool
	GetAnalysisRunAllowed      bool
	ListAnalysisRunsAllowed    bool
	GetAnalysisReviewAllowed   bool
	GetAnalysisMetricAllowed   bool
	ListAnalysisUnitsAllowed   bool
	GetAnalysisUnitAllowed     bool
	ListAnalysisPairsAllowed   bool

	GetAnalysisUnitEvidenceAllowed bool
}

func (Caller) String() string     { return "OwnerQueryCaller(redacted)" }
func (c Caller) GoString() string { return c.String() }

type Options struct {
	Keys                []Key
	Callers             []Caller
	Check               authority.Check
	Now                 func() time.Time
	Account             func(context.Context, ownerquery.Request) (ownerquery.Account, error)
	Book                func(context.Context, ownerquery.Request) (ownerquery.Book, error)
	ListAccounts        func(context.Context, ownerquery.ListAccountsQuery) (ownerquery.AccountPage, error)
	ListBooks           func(context.Context, ownerquery.ListBooksQuery) (ownerquery.BookPage, error)
	CreateAccount       func(context.Context, accountcreate.Command, int64) (accountcreate.Result, error)
	CreateBook          func(context.Context, bookcreate.Command, int64) (bookcreate.Result, error)
	DeleteBook          bookdelete.Execute
	DeleteAccount       accountdelete.ExecuteAuthorized
	DeleteArtifact      artifactdelete.ExecuteAuthorized
	DeleteImportSession sessiondelete.ExecuteAuthorized
	CreateImport        importcreate.Admit
	ValidateImport      importvalidate.Execute
	RetryImport         importretry.Execute
	GetImportSession    importsession.Get
	ListImportSessions  importsession.List
	UploadArtifact      importartifact.UploadSession
	GetLedgerRevision   ledgerrevision.Get
	ListLedgerRevisions ledgerrevision.List
	// Analysis serves the Authorize capabilities of the ADR-102 and ADR-106 to ADR-108 operations, which hold no use case here.
	Analysis    bool
	Timeout     time.Duration
	MaxInFlight int
}

type credential struct {
	hash    [32]byte
	actor   string
	allowed map[authority.Profile]bool
}

var actorPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
var credentialPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43,128}$`)

func New(o Options) (*Gate, error) {
	if len(o.Keys) == 0 || len(o.Keys) > 32 || len(o.Callers) == 0 || len(o.Callers) > 64 ||
		o.Check == nil || o.Now == nil || (o.Account == nil) != (o.Book == nil) ||
		!servesOperation(o) || o.Timeout <= 0 || o.MaxInFlight < 1 || o.MaxInFlight > 1024 {
		return nil, owneradmission.ErrConfig
	}
	g := &Gate{
		keys: make(map[keyID]*rsa.PublicKey), check: o.Check, now: o.Now,
		account: o.Account, book: o.Book, listAccounts: o.ListAccounts, listBooks: o.ListBooks,
		createAccount: o.CreateAccount, createBook: o.CreateBook, createImport: o.CreateImport, validateImport: o.ValidateImport, getImportSession: o.GetImportSession,
		retryImport:        o.RetryImport,
		deleteBook:         o.DeleteBook,
		deleteAccount:      o.DeleteAccount,
		deleteArtifact:     o.DeleteArtifact,
		deleteSession:      o.DeleteImportSession,
		listImportSessions: o.ListImportSessions,
		uploadArtifact:     o.UploadArtifact,
		budget:             o.Timeout, slots: make(chan struct{}, o.MaxInFlight),

		getLedgerRevision: o.GetLedgerRevision, listLedgerRevisions: o.ListLedgerRevisions,
	}
	for _, key := range o.Keys {
		id := keyID{key.Issuer, key.KID}
		if !boundedText(key.Issuer, 512) || !boundedText(key.KID, 128) || key.Public == nil || key.Public.N == nil ||
			key.Public.N.Sign() <= 0 ||
			key.Public.N.BitLen() < 2048 || key.Public.N.BitLen() > 4096 || key.Public.N.Bit(0) == 0 || key.Public.E != 65537 || g.keys[id] != nil {
			return nil, owneradmission.ErrConfig
		}
		g.keys[id] = &rsa.PublicKey{N: new(big.Int).Set(key.Public.N), E: key.Public.E}
	}
	actors := map[string]bool{}
	hashes := map[[32]byte]bool{}
	for _, caller := range o.Callers {
		if !actorPattern.MatchString(caller.ID) || actors[caller.ID] || len(caller.Credentials) < 1 || len(caller.Credentials) > 2 {
			return nil, owneradmission.ErrConfig
		}
		allowed, err := allowedOperations(caller, o)
		if err != nil {
			return nil, err
		}
		actors[caller.ID] = true
		for _, raw := range caller.Credentials {
			hash := sha256.Sum256([]byte(raw))
			if !credentialPattern.MatchString(raw) || hashes[hash] {
				return nil, owneradmission.ErrConfig
			}
			hashes[hash] = true
			g.callers = append(g.callers, credential{hash: hash, actor: caller.ID, allowed: allowed})
		}
	}
	return g, nil
}

// Close is called after owner-managed request drain/join. It prevents subsequent admission.
func (g *Gate) Close() {
	if g != nil {
		g.closed.Store(true)
	}
}

func (g *Gate) Account(ctx context.Context, request owneradmission.Request) (ownerquery.Account, error) {
	return g.AccountInput(ctx, request, func() (string, error) { return request.ResourceID, nil })
}

// AccountInput decodes bounded input after authentication/authority and before the query.
func (g *Gate) AccountInput(ctx context.Context, request owneradmission.Request, decode func() (string, error)) (ownerquery.Account, error) {
	var result ownerquery.Account
	err := g.run(ctx, request, authority.MetadataProfile, func(ctx context.Context, member string) error {
		if decode == nil || g.account == nil {
			return ownerquery.ErrUnavailable
		}
		resourceID, err := decode()
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		result, err = g.account(ctx, ownerquery.Request{OwnerID: member, ResourceID: resourceID})
		return err
	})
	if err != nil {
		return ownerquery.Account{}, err
	}
	return result, nil
}

func (g *Gate) Book(ctx context.Context, request owneradmission.Request) (ownerquery.Book, error) {
	return g.BookInput(ctx, request, func() (string, error) { return request.ResourceID, nil })
}

// BookInput decodes bounded input after authentication/authority and before the query.
func (g *Gate) BookInput(ctx context.Context, request owneradmission.Request, decode func() (string, error)) (ownerquery.Book, error) {
	var result ownerquery.Book
	err := g.run(ctx, request, authority.MetadataProfile, func(ctx context.Context, member string) error {
		if decode == nil || g.book == nil {
			return ownerquery.ErrUnavailable
		}
		resourceID, err := decode()
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		result, err = g.book(ctx, ownerquery.Request{OwnerID: member, ResourceID: resourceID})
		return err
	})
	if err != nil {
		return ownerquery.Book{}, err
	}
	return result, nil
}

func (g *Gate) run(parent context.Context, request owneradmission.Request, profile authority.Profile, query func(context.Context, string) error) error {
	return g.runWithDecision(parent, request, profile, func(ctx context.Context, decision authority.Decision) error {
		return query(ctx, decision.MemberID)
	})
}

// runWithDecision admits one request and runs its operation: a free slot, the calling service, its user
// delegation, the caller's permission and the current Member authority, in this order.
func (g *Gate) runWithDecision(
	parent context.Context, request owneradmission.Request, profile authority.Profile,
	execute func(context.Context, authority.Decision) error,
) (err error) {
	if parent == nil || g == nil || g.now == nil || !profile.Valid() || g.closed.Load() {
		return owneradmission.ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(parent, g.budget)
	defer cancel()
	defer func() {
		if ctx.Err() != nil && !outlivesRequest(err) {
			err = ctx.Err()
		}
	}()
	if ctx.Err() != nil {
		return ctx.Err()
	}

	if !g.enter() {
		return owneradmission.ErrUnavailable
	}
	defer g.leave()

	caller, err := g.authenticate(request.ServiceCredential)
	if err != nil {
		return err
	}
	expected, err := g.verify(request.Delegation, caller.actor, g.now().Unix(), profile)
	if err != nil {
		return err
	}
	if !caller.allowed[profile] {
		return owneradmission.ErrForbidden
	}
	decision, err := g.checkMember(ctx, expected)
	if err != nil {
		return err
	}

	return operationError(profile, execute(ctx, decision))
}

// enter takes a slot without waiting. The caller must leave only after a successful enter.
func (g *Gate) enter() bool {
	select {
	case g.slots <- struct{}{}:
	default:
		return false
	}
	if g.closed.Load() {
		g.leave()
		return false
	}
	return true
}

func (g *Gate) leave() { <-g.slots }

// authenticate compares every credential, so the time does not tell which one matched.
func (g *Gate) authenticate(serviceCredential string) (credential, error) {
	if !credentialPattern.MatchString(serviceCredential) {
		return credential{}, owneradmission.ErrService
	}

	hash := sha256.Sum256([]byte(serviceCredential))
	var caller credential
	for _, candidate := range g.callers {
		if subtle.ConstantTimeCompare(hash[:], candidate.hash[:]) == 1 {
			caller = candidate
		}
	}
	if caller.actor == "" {
		return credential{}, owneradmission.ErrService
	}
	return caller, nil
}

// checkMember asks for the current authority of the Member that the verified delegation names.
func (g *Gate) checkMember(ctx context.Context, expected authority.Expected) (authority.Decision, error) {
	if ctx.Err() != nil {
		return authority.Decision{}, ctx.Err()
	}
	decision, err := g.check(ctx, expected)
	if err != nil {
		return authority.Decision{}, authorityError(err)
	}
	if ctx.Err() != nil {
		return authority.Decision{}, ctx.Err()
	}

	if decision.MemberID != expected.Subject || !positiveID(decision.PolicyRevision) {
		return authority.Decision{}, owneradmission.ErrAuthorityUnavailable
	}
	// The delegation may have expired during the authority check.
	if !validTime(expected.IssuedAt, expected.NotBefore, expected.ExpiresAt, g.now().Unix()) {
		return authority.Decision{}, owneradmission.ErrDelegation
	}
	return decision, nil
}
