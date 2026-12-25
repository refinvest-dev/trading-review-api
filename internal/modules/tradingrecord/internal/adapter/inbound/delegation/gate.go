package delegation

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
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
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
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
	getImportSession   importsession.Get
	listImportSessions importsession.List
	uploadArtifact     importartifact.UploadSession
	budget             time.Duration
	slots              chan struct{}
	closed             atomic.Bool
}

type Key struct {
	Issuer, KID string
	Public      *rsa.PublicKey
}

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
	GetImportSession    importsession.Get
	ListImportSessions  importsession.List
	UploadArtifact      importartifact.UploadSession
	// Analysis serves the Authorize capabilities of the ADR-102 and ADR-106 operations, which hold no use case here.
	Analysis    bool
	Timeout     time.Duration
	MaxInFlight int
}

type credential struct {
	hash                     [32]byte
	actor                    string
	readAllowed              bool
	accountListAllowed       bool
	bookListAllowed          bool
	accountCreateAllowed     bool
	bookCreateAllowed        bool
	bookDeleteAllowed        bool
	accountDeleteAllowed     bool
	artifactDeleteAllowed    bool
	sessionDeleteAllowed     bool
	importCreateAllowed      bool
	importValidateAllowed    bool
	importSessionGetAllowed  bool
	importSessionListAllowed bool
	artifactUploadAllowed    bool
	analysisAdmitAllowed     bool
	analysisRunGetAllowed    bool
	analysisRunListAllowed   bool
	analysisReviewGetAllowed bool
	analysisMetricGetAllowed bool
	analysisUnitListAllowed  bool
	analysisUnitGetAllowed   bool
}

var actorPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
var credentialPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43,128}$`)

func New(o Options) (*Gate, error) {
	hasOperation := o.Account != nil || o.ListAccounts != nil || o.ListBooks != nil || o.GetImportSession != nil ||
		o.ListImportSessions != nil || o.CreateAccount != nil || o.CreateBook != nil || o.CreateImport != nil ||
		o.UploadArtifact != nil || o.DeleteBook != nil || o.DeleteAccount != nil || o.DeleteArtifact != nil ||
		o.ValidateImport != nil || o.DeleteImportSession != nil || o.Analysis
	if len(o.Keys) == 0 || len(o.Keys) > 32 || len(o.Callers) == 0 || len(o.Callers) > 64 ||
		o.Check == nil || o.Now == nil || (o.Account == nil) != (o.Book == nil) ||
		!hasOperation || o.Timeout <= 0 || o.MaxInFlight < 1 || o.MaxInFlight > 1024 {
		return nil, owneradmission.ErrConfig
	}
	g := &Gate{
		keys: make(map[keyID]*rsa.PublicKey), check: o.Check, now: o.Now,
		account: o.Account, book: o.Book, listAccounts: o.ListAccounts, listBooks: o.ListBooks,
		createAccount: o.CreateAccount, createBook: o.CreateBook, createImport: o.CreateImport, validateImport: o.ValidateImport, getImportSession: o.GetImportSession,
		deleteBook:         o.DeleteBook,
		deleteAccount:      o.DeleteAccount,
		deleteArtifact:     o.DeleteArtifact,
		deleteSession:      o.DeleteImportSession,
		listImportSessions: o.ListImportSessions,
		uploadArtifact:     o.UploadArtifact,
		budget:             o.Timeout, slots: make(chan struct{}, o.MaxInFlight),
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
		if caller.ListAccountsAllowed && o.ListAccounts == nil {
			return nil, owneradmission.ErrConfig
		}
		if caller.ListBooksAllowed && o.ListBooks == nil {
			return nil, owneradmission.ErrConfig
		}
		if caller.CreateAccountAllowed && (o.CreateAccount == nil || caller.ID != "core-api") {
			return nil, owneradmission.ErrConfig
		}
		if caller.CreateBookAllowed && (o.CreateBook == nil || caller.ID != "core-api") {
			return nil, owneradmission.ErrConfig
		}
		if caller.DeleteBookAllowed && (o.DeleteBook == nil || caller.ID != "core-api") {
			return nil, owneradmission.ErrConfig
		}
		if caller.DeleteAccountAllowed && (o.DeleteAccount == nil || caller.ID != "core-api") {
			return nil, owneradmission.ErrConfig
		}
		if caller.DeleteArtifactAllowed && (o.DeleteArtifact == nil || caller.ID != "core-api") {
			return nil, owneradmission.ErrConfig
		}
		if caller.DeleteImportSessionAllowed && (o.DeleteImportSession == nil || caller.ID != "core-api") {
			return nil, owneradmission.ErrConfig
		}
		if caller.CreateImportAllowed && (o.CreateImport == nil || caller.ID != "core-api") {
			return nil, owneradmission.ErrConfig
		}
		if caller.ValidateImportAllowed && (o.ValidateImport == nil || caller.ID != "core-api") {
			return nil, owneradmission.ErrConfig
		}
		if caller.GetImportSessionAllowed && (o.GetImportSession == nil || caller.ID != "core-api") {
			return nil, owneradmission.ErrConfig
		}
		if caller.ListImportSessionsAllowed && (o.ListImportSessions == nil || caller.ID != "core-api") {
			return nil, owneradmission.ErrConfig
		}
		if caller.UploadArtifactAllowed && (o.UploadArtifact == nil || caller.ID != "core-api") {
			return nil, owneradmission.ErrConfig
		}
		analysis := caller.AdmitAnalysisAllowed || caller.GetAnalysisRunAllowed || caller.ListAnalysisRunsAllowed ||
			caller.GetAnalysisReviewAllowed || caller.GetAnalysisMetricAllowed ||
			caller.ListAnalysisUnitsAllowed || caller.GetAnalysisUnitAllowed
		if analysis && (!o.Analysis || caller.ID != "core-api") {
			return nil, owneradmission.ErrConfig
		}
		actors[caller.ID] = true
		for _, raw := range caller.Credentials {
			hash := sha256.Sum256([]byte(raw))
			if !credentialPattern.MatchString(raw) || hashes[hash] {
				return nil, owneradmission.ErrConfig
			}
			hashes[hash] = true
			g.callers = append(g.callers, credential{
				hash: hash, actor: caller.ID,
				readAllowed:              caller.ReadAllowed,
				accountListAllowed:       caller.ListAccountsAllowed,
				bookListAllowed:          caller.ListBooksAllowed,
				accountCreateAllowed:     caller.CreateAccountAllowed,
				bookCreateAllowed:        caller.CreateBookAllowed,
				bookDeleteAllowed:        caller.DeleteBookAllowed,
				accountDeleteAllowed:     caller.DeleteAccountAllowed,
				artifactDeleteAllowed:    caller.DeleteArtifactAllowed,
				sessionDeleteAllowed:     caller.DeleteImportSessionAllowed,
				importCreateAllowed:      caller.CreateImportAllowed,
				importValidateAllowed:    caller.ValidateImportAllowed,
				importSessionGetAllowed:  caller.GetImportSessionAllowed,
				importSessionListAllowed: caller.ListImportSessionsAllowed,
				artifactUploadAllowed:    caller.UploadArtifactAllowed,
				analysisAdmitAllowed:     caller.AdmitAnalysisAllowed,
				analysisRunGetAllowed:    caller.GetAnalysisRunAllowed,
				analysisRunListAllowed:   caller.ListAnalysisRunsAllowed,
				analysisReviewGetAllowed: caller.GetAnalysisReviewAllowed,
				analysisMetricGetAllowed: caller.GetAnalysisMetricAllowed,
				analysisUnitListAllowed:  caller.ListAnalysisUnitsAllowed,
				analysisUnitGetAllowed:   caller.GetAnalysisUnitAllowed,
			})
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
		if ctx.Err() != nil && !errors.Is(err, accountcreate.ErrOutcomeUnknown) && !errors.Is(err, bookcreate.ErrOutcomeUnknown) &&
			!errors.Is(err, bookdelete.ErrOutcomeUnknown) && !errors.Is(err, accountdelete.ErrOutcomeUnknown) &&
			!errors.Is(err, artifactdelete.ErrOutcomeUnknown) && !errors.Is(err, sessiondelete.ErrOutcomeUnknown) &&
			!errors.Is(err, importcreate.ErrOutcomeUnknown) && !errors.Is(err, importvalidate.ErrOutcomeUnknown) &&
			!errors.Is(err, importartifact.ErrOutcomeUnknown) &&
			!errors.Is(err, importartifact.ErrBodyDeadline) {
			err = ctx.Err()
		}
	}()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	select {
	case g.slots <- struct{}{}:
		defer func() { <-g.slots }()
	default:
		return owneradmission.ErrUnavailable
	}
	if g.closed.Load() {
		return owneradmission.ErrUnavailable
	}
	if !credentialPattern.MatchString(request.ServiceCredential) {
		return owneradmission.ErrService
	}
	hash := sha256.Sum256([]byte(request.ServiceCredential))
	var actor string
	var allowed bool
	for _, candidate := range g.callers {
		if subtle.ConstantTimeCompare(hash[:], candidate.hash[:]) == 1 {
			actor, allowed = candidate.actor, candidate.readAllowed
			switch profile {
			case authority.AccountListProfile:
				allowed = candidate.accountListAllowed
			case authority.BookListProfile:
				allowed = candidate.bookListAllowed
			case authority.AccountCreateProfile:
				allowed = candidate.accountCreateAllowed
			case authority.BookCreateProfile:
				allowed = candidate.bookCreateAllowed
			case authority.BookDeleteProfile:
				allowed = candidate.bookDeleteAllowed
			case authority.AccountDeleteProfile:
				allowed = candidate.accountDeleteAllowed
			case authority.ImportArtifactDeleteProfile:
				allowed = candidate.artifactDeleteAllowed
			case authority.ImportSessionDeleteProfile:
				allowed = candidate.sessionDeleteAllowed
			case authority.ImportCreateProfile:
				allowed = candidate.importCreateAllowed
			case authority.ImportValidateProfile:
				allowed = candidate.importValidateAllowed
			case authority.ImportSessionGetProfile:
				allowed = candidate.importSessionGetAllowed
			case authority.ImportSessionListProfile:
				allowed = candidate.importSessionListAllowed
			case authority.ImportArtifactUploadProfile:
				allowed = candidate.artifactUploadAllowed
			case authority.AnalysisAdmitProfile:
				allowed = candidate.analysisAdmitAllowed
			case authority.AnalysisRunGetProfile:
				allowed = candidate.analysisRunGetAllowed
			case authority.AnalysisRunListProfile:
				allowed = candidate.analysisRunListAllowed
			case authority.AnalysisReviewGetProfile:
				allowed = candidate.analysisReviewGetAllowed
			case authority.AnalysisMetricGetProfile:
				allowed = candidate.analysisMetricGetAllowed
			case authority.AnalysisUnitListProfile:
				allowed = candidate.analysisUnitListAllowed
			case authority.AnalysisUnitGetProfile:
				allowed = candidate.analysisUnitGetAllowed
			}
		}
	}
	if actor == "" {
		return owneradmission.ErrService
	}
	expected, err := g.verify(request.Delegation, actor, g.now().Unix(), profile)
	if err != nil {
		return err
	}
	if !allowed {
		return owneradmission.ErrForbidden
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	decision, err := g.check(ctx, expected)
	if err != nil {
		for _, kind := range []error{context.Canceled, context.DeadlineExceeded, owneradmission.ErrMemberDenied, owneradmission.ErrAuthorityUnavailable} {
			if errors.Is(err, kind) {
				return kind
			}
		}
		return owneradmission.ErrAuthorityUnavailable
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if decision.MemberID != expected.Subject || !positiveID(decision.PolicyRevision) {
		return owneradmission.ErrAuthorityUnavailable
	}
	if !validTime(expected.IssuedAt, expected.NotBefore, expected.ExpiresAt, g.now().Unix()) {
		return owneradmission.ErrDelegation
	}

	err = execute(ctx, decision)
	// The Analysis module classifies its own errors.
	if err == nil || profile.IsWrite() || profile.IsAnalysis() {
		return err
	}
	if profile == authority.ImportSessionGetProfile || profile == authority.ImportSessionListProfile {
		switch {
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded),
			errors.Is(err, importsession.ErrInvalidArgument), errors.Is(err, importsession.ErrNotFound),
			errors.Is(err, importsession.ErrDeleted), errors.Is(err, importsession.ErrUnavailable):
			return err
		default:
			return importsession.ErrIntegrity
		}
	}
	if profile == authority.AccountListProfile && (errors.Is(err, ownerquery.ErrNotFound) || errors.Is(err, ownerquery.ErrDeleted)) {
		return ownerquery.ErrUnavailable
	}
	for _, kind := range []error{context.Canceled, context.DeadlineExceeded, ownerquery.ErrInvalidArgument, ownerquery.ErrNotFound, ownerquery.ErrDeleted} {
		if errors.Is(err, kind) {
			return kind
		}
	}
	return ownerquery.ErrUnavailable
}
