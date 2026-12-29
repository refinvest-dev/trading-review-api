package delegation_test

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/golang-jwt/jwt/v5"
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
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/delegation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

const (
	verifiedOwner = "9007199254740993"
	forgedOwner   = "9007199254740994"

	readAudience   = "refinvest:trading-review:owner-query:v1"
	writeAudience  = "refinvest:trading-review:account-book:v1"
	importAudience = "refinvest:trading-review:import:v1"
)

// useCase stands for the use case behind every operation and records what reaches it.
type useCase struct {
	inputs   int
	owners   []string
	revision int64
	answer   func() error
}

func (u *useCase) run(owner string, revision int64) error {
	u.owners, u.revision = append(u.owners, owner), revision
	if u.answer != nil {
		return u.answer()
	}
	return nil
}

func (u *useCase) runID(owner, revision int64) error {
	return u.run(strconv.FormatInt(owner, 10), revision)
}

// input counts a request decode, which must come after the authority check.
func input[T any](u *useCase, value T) func() (T, error) {
	return func() (T, error) {
		u.inputs++
		return value, nil
	}
}

func failure[T any](_ T, err error) error { return err }

type operation struct {
	name, audience, scope string
	// writes is true when the use case also needs the checked Member revision.
	writes bool
	grant  func(*delegation.Caller)
	serve  func(*delegation.Options, *useCase)
	remove func(*delegation.Options)
	call   func(context.Context, *delegation.Gate, owneradmission.Request, *useCase) error
}

var operations = []operation{
	{
		name: "read Account", audience: readAudience, scope: "trading-review:owner:read",
		grant: func(c *delegation.Caller) { c.ReadAllowed = true },
		serve: func(o *delegation.Options, u *useCase) {
			o.Account = func(_ context.Context, q ownerquery.Request) (ownerquery.Account, error) {
				return ownerquery.Account{}, u.run(q.OwnerID, 0)
			}
		},
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return failure(g.AccountInput(ctx, r, input(u, "1")))
		},
	},
	{
		name: "read Book", audience: readAudience, scope: "trading-review:owner:read",
		grant: func(c *delegation.Caller) { c.ReadAllowed = true },
		serve: func(o *delegation.Options, u *useCase) {
			o.Book = func(_ context.Context, q ownerquery.Request) (ownerquery.Book, error) {
				return ownerquery.Book{}, u.run(q.OwnerID, 0)
			}
		},
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return failure(g.BookInput(ctx, r, input(u, "1")))
		},
	},
	{
		name: "list Accounts", audience: readAudience, scope: "trading-review:owner:accounts:list",
		grant: func(c *delegation.Caller) { c.ListAccountsAllowed = true },
		serve: func(o *delegation.Options, u *useCase) {
			o.ListAccounts = func(_ context.Context, q ownerquery.ListAccountsQuery) (ownerquery.AccountPage, error) {
				return ownerquery.AccountPage{}, u.run(q.OwnerID, 0)
			}
		},
		remove: func(o *delegation.Options) { o.ListAccounts = nil },
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return failure(g.ListAccountsInput(ctx, r, input(u, owneradmission.AccountListQuery{Size: 1})))
		},
	},
	{
		name: "list Books", audience: readAudience, scope: "trading-review:owner:books:list",
		grant: func(c *delegation.Caller) { c.ListBooksAllowed = true },
		serve: func(o *delegation.Options, u *useCase) {
			o.ListBooks = func(_ context.Context, q ownerquery.ListBooksQuery) (ownerquery.BookPage, error) {
				return ownerquery.BookPage{}, u.run(q.OwnerID, 0)
			}
		},
		remove: func(o *delegation.Options) { o.ListBooks = nil },
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return failure(g.ListBooksInput(ctx, r, input(u, owneradmission.BookListQuery{AccountID: "1", Size: 1})))
		},
	},
	{
		name: "create Account", audience: writeAudience, scope: "trading-review:owner:accounts:create", writes: true,
		grant: func(c *delegation.Caller) { c.CreateAccountAllowed = true },
		serve: func(o *delegation.Options, u *useCase) {
			o.CreateAccount = func(_ context.Context, cmd accountcreate.Command, revision int64) (accountcreate.Result, error) {
				return accountcreate.Result{}, u.run(cmd.OwnerID, revision)
			}
		},
		remove: func(o *delegation.Options) { o.CreateAccount = nil },
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return failure(g.CreateAccountInput(ctx, r, input(u, accountcreate.Command{OwnerID: forgedOwner})))
		},
	},
	{
		name: "create Book", audience: writeAudience, scope: "trading-review:owner:books:create", writes: true,
		grant: func(c *delegation.Caller) { c.CreateBookAllowed = true },
		serve: func(o *delegation.Options, u *useCase) {
			o.CreateBook = func(_ context.Context, cmd bookcreate.Command, revision int64) (bookcreate.Result, error) {
				return bookcreate.Result{}, u.run(cmd.OwnerID, revision)
			}
		},
		remove: func(o *delegation.Options) { o.CreateBook = nil },
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return failure(g.CreateBookInput(ctx, r, input(u, bookcreate.Command{OwnerID: forgedOwner})))
		},
	},
	{
		name: "delete Book", audience: writeAudience, scope: "trading-review:owner:books:delete", writes: true,
		grant: func(c *delegation.Caller) { c.DeleteBookAllowed = true },
		serve: func(o *delegation.Options, u *useCase) {
			o.DeleteBook = func(_ context.Context, cmd bookdelete.Command, revision int64) (bookdelete.Receipt, error) {
				return bookdelete.Receipt{}, u.run(cmd.OwnerID, revision)
			}
		},
		remove: func(o *delegation.Options) { o.DeleteBook = nil },
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return failure(g.DeleteBookInput(ctx, r, input(u, bookdelete.Input{})))
		},
	},
	{
		name: "delete Account", audience: writeAudience, scope: "trading-review:owner:accounts:delete", writes: true,
		grant: func(c *delegation.Caller) { c.DeleteAccountAllowed = true },
		serve: func(o *delegation.Options, u *useCase) {
			o.DeleteAccount = func(_ context.Context, cmd accountdelete.Command, revision int64) (accountdelete.Receipt, error) {
				return accountdelete.Receipt{}, u.runID(cmd.OwnerID, revision)
			}
		},
		remove: func(o *delegation.Options) { o.DeleteAccount = nil },
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return failure(g.DeleteAccountInput(ctx, r, input(u, accountdelete.Input{})))
		},
	},
	{
		name: "create Import", audience: importAudience, scope: "trading-review:import:create", writes: true,
		grant: func(c *delegation.Caller) { c.CreateImportAllowed = true },
		serve: func(o *delegation.Options, u *useCase) {
			o.CreateImport = func(_ context.Context, cmd importcreate.Command, revision int64) (importsession.SessionView, error) {
				return importsession.SessionView{}, u.run(cmd.OwnerID, revision)
			}
		},
		remove: func(o *delegation.Options) { o.CreateImport = nil },
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return failure(g.CreateImportInput(ctx, r, input(u, importcreate.Command{OwnerID: forgedOwner})))
		},
	},
	{
		name: "validate Import", audience: importAudience, scope: "trading-review:import:validate", writes: true,
		grant: func(c *delegation.Caller) { c.ValidateImportAllowed = true },
		serve: func(o *delegation.Options, u *useCase) {
			o.ValidateImport = func(_ context.Context, cmd importvalidate.Command) (importsession.SessionView, error) {
				return importsession.SessionView{}, u.runID(cmd.OwnerID, cmd.MemberRevision)
			}
		},
		remove: func(o *delegation.Options) { o.ValidateImport = nil },
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return failure(g.ValidateImportInput(ctx, r, input(u, importvalidate.Command{OwnerID: 1, MemberRevision: 1})))
		},
	},
	{
		name: "retry Import", audience: importAudience, scope: "trading-review:import:retry", writes: true,
		grant: func(c *delegation.Caller) { c.RetryImportAllowed = true },
		serve: func(o *delegation.Options, u *useCase) {
			o.RetryImport = func(_ context.Context, cmd importretry.Command) (importsession.SessionView, error) {
				return importsession.SessionView{}, u.runID(cmd.OwnerID, cmd.MemberRevision)
			}
		},
		remove: func(o *delegation.Options) { o.RetryImport = nil },
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return failure(g.RetryImportInput(ctx, r, input(u, importretry.Command{OwnerID: 1, MemberRevision: 1})))
		},
	},
	{
		name: "get ImportSession", audience: importAudience, scope: "trading-review:import:session:read",
		grant: func(c *delegation.Caller) { c.GetImportSessionAllowed = true },
		serve: func(o *delegation.Options, u *useCase) {
			o.GetImportSession = func(_ context.Context, q importsession.Query) (importsession.SessionView, error) {
				return importsession.SessionView{}, u.run(q.OwnerID, 0)
			}
		},
		remove: func(o *delegation.Options) { o.GetImportSession = nil },
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return failure(g.GetImportSessionInput(ctx, r, input(u, "1")))
		},
	},
	{
		name: "list ImportSessions", audience: importAudience, scope: "trading-review:import:sessions:list",
		grant: func(c *delegation.Caller) { c.ListImportSessionsAllowed = true },
		serve: func(o *delegation.Options, u *useCase) {
			o.ListImportSessions = func(_ context.Context, q importsession.ListQuery) (importsession.Page, error) {
				return importsession.Page{}, u.run(q.OwnerID, 0)
			}
		},
		remove: func(o *delegation.Options) { o.ListImportSessions = nil },
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return failure(g.ListImportSessionsInput(ctx, r, input(u, owneradmission.ImportSessionListQuery{})))
		},
	},
	{
		name: "upload artifact", audience: importAudience, scope: "trading-review:import:upload", writes: true,
		grant: func(c *delegation.Caller) { c.UploadArtifactAllowed = true },
		serve: func(o *delegation.Options, u *useCase) {
			o.UploadArtifact = func(
				ctx context.Context, owner, _ string, revision int64, read importartifact.ReadUpload,
			) (importartifact.Result, error) {
				if _, _, err := read(ctx); err != nil {
					return importartifact.Result{}, err
				}
				return importartifact.Result{}, u.run(owner, revision)
			}
		},
		remove: func(o *delegation.Options) { o.UploadArtifact = nil },
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return failure(g.UploadImportArtifactInput(ctx, r, "1", uploadBody(u)))
		},
	},
	{
		name: "delete artifact", audience: importAudience, scope: "trading-review:import:artifact:delete", writes: true,
		grant: func(c *delegation.Caller) { c.DeleteArtifactAllowed = true },
		serve: func(o *delegation.Options, u *useCase) {
			o.DeleteArtifact = func(_ context.Context, cmd artifactdelete.Command, revision int64) (artifactdelete.Receipt, error) {
				return artifactdelete.Receipt{}, u.runID(cmd.OwnerID, revision)
			}
		},
		remove: func(o *delegation.Options) { o.DeleteArtifact = nil },
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return failure(g.DeleteArtifactInput(ctx, r, input(u, artifactdelete.Input{})))
		},
	},
	{
		name: "delete ImportSession", audience: importAudience, scope: "trading-review:import:session:delete", writes: true,
		grant: func(c *delegation.Caller) { c.DeleteImportSessionAllowed = true },
		serve: func(o *delegation.Options, u *useCase) {
			o.DeleteImportSession = func(_ context.Context, cmd sessiondelete.Command, revision int64) (sessiondelete.Receipt, error) {
				return sessiondelete.Receipt{}, u.runID(cmd.OwnerID, revision)
			}
		},
		remove: func(o *delegation.Options) { o.DeleteImportSession = nil },
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return failure(g.DeleteImportSessionInput(ctx, r, input(u, sessiondelete.Input{})))
		},
	},
	{
		name: "get LedgerRevision", audience: "refinvest:trading-review:ledger:v1", scope: "trading-review:ledger:revision:read",
		grant: func(c *delegation.Caller) { c.GetLedgerRevisionAllowed = true },
		serve: func(o *delegation.Options, u *useCase) {
			o.GetLedgerRevision = func(_ context.Context, q ledgerrevision.Query) (ledgerrevision.Revision, error) {
				return ledgerrevision.Revision{}, u.run(q.OwnerID, 0)
			}
		},
		remove: func(o *delegation.Options) { o.GetLedgerRevision = nil },
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return failure(g.GetLedgerRevisionInput(ctx, r, input(u, "1")))
		},
	},
	{
		name: "list LedgerRevisions", audience: "refinvest:trading-review:ledger:v1", scope: "trading-review:ledger:revisions:list",
		grant: func(c *delegation.Caller) { c.ListLedgerRevisionsAllowed = true },
		serve: func(o *delegation.Options, u *useCase) {
			o.ListLedgerRevisions = func(_ context.Context, q ledgerrevision.ListQuery) (ledgerrevision.Page, error) {
				return ledgerrevision.Page{}, u.run(q.OwnerID, 0)
			}
		},
		remove: func(o *delegation.Options) { o.ListLedgerRevisions = nil },
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return failure(g.ListLedgerRevisionsInput(ctx, r, input(u, owneradmission.LedgerRevisionListQuery{})))
		},
	},
	analysisOperation("admit Analysis", "trading-review:analysis:admit",
		func(c *delegation.Caller) { c.AdmitAnalysisAllowed = true },
		func(a owneradmission.AnalysisAccess) owneradmission.Authorize { return a.Admit }),
	analysisOperation("get AnalysisRun", "trading-review:analysis:run:read",
		func(c *delegation.Caller) { c.GetAnalysisRunAllowed = true },
		func(a owneradmission.AnalysisAccess) owneradmission.Authorize { return a.GetRun }),
	analysisOperation("list AnalysisRuns", "trading-review:analysis:runs:list",
		func(c *delegation.Caller) { c.ListAnalysisRunsAllowed = true },
		func(a owneradmission.AnalysisAccess) owneradmission.Authorize { return a.ListRuns }),
	analysisOperation("get Review", "trading-review:analysis:review:read",
		func(c *delegation.Caller) { c.GetAnalysisReviewAllowed = true },
		func(a owneradmission.AnalysisAccess) owneradmission.Authorize { return a.GetReview }),
	analysisOperation("get Metric", "trading-review:analysis:metric:read",
		func(c *delegation.Caller) { c.GetAnalysisMetricAllowed = true },
		func(a owneradmission.AnalysisAccess) owneradmission.Authorize { return a.GetMetric }),
	analysisOperation("list ReviewUnits", "trading-review:analysis:review-units:list",
		func(c *delegation.Caller) { c.ListAnalysisUnitsAllowed = true },
		func(a owneradmission.AnalysisAccess) owneradmission.Authorize { return a.ListUnits }),
	analysisOperation("get ReviewUnit", "trading-review:analysis:review-unit:read",
		func(c *delegation.Caller) { c.GetAnalysisUnitAllowed = true },
		func(a owneradmission.AnalysisAccess) owneradmission.Authorize { return a.GetUnit }),
	analysisOperation("get the evidence of a ReviewUnit", "trading-review:analysis:review-unit-evidence:read",
		func(c *delegation.Caller) { c.GetAnalysisUnitEvidenceAllowed = true },
		func(a owneradmission.AnalysisAccess) owneradmission.Authorize { return a.GetUnitEvidence }),
	analysisOperation("list exposure pairs", "trading-review:analysis:metric-pairs:list",
		func(c *delegation.Caller) { c.ListAnalysisPairsAllowed = true },
		func(a owneradmission.AnalysisAccess) owneradmission.Authorize { return a.ListPairs }),
}

// analysisOperation always receives the revision: the Analysis module owns the use case behind it.
func analysisOperation(
	name, scope string, grant func(*delegation.Caller),
	authorize func(owneradmission.AnalysisAccess) owneradmission.Authorize,
) operation {
	return operation{
		name: name, audience: analysisAudience, scope: scope, writes: true, grant: grant,
		serve:  func(o *delegation.Options, _ *useCase) { o.Analysis = true },
		remove: func(o *delegation.Options) { o.Analysis = false },
		call: func(ctx context.Context, g *delegation.Gate, r owneradmission.Request, u *useCase) error {
			return authorize(g.Analysis())(ctx, r, func(_ context.Context, member owneradmission.Member) error {
				u.inputs++
				return u.run(member.ID, member.Revision)
			})
		},
	}
}

func (op operation) request(t *testing.T) owneradmission.Request {
	t.Helper()
	return owneradmission.Request{ServiceCredential: credential, Delegation: token(t, func(c jwt.MapClaims) {
		c["aud"], c["scope"] = op.audience, op.scope
	})}
}

// operationOptions serves every operation and gives the caller only the permissions of granted.
func operationOptions(t *testing.T, u *useCase, granted ...operation) delegation.Options {
	t.Helper()
	o := options(t, new(int))
	o.Callers = []delegation.Caller{{ID: "core-api", Credentials: []string{credential}}}
	for _, op := range operations {
		op.serve(&o, u)
	}
	for _, op := range granted {
		op.grant(&o.Callers[0])
	}
	return o
}

func openGate(t *testing.T, o delegation.Options) *delegation.Gate {
	t.Helper()
	gate, err := delegation.New(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gate.Close)
	return gate
}

func TestOperationRunsForTheVerifiedMember(t *testing.T) {
	for _, op := range operations {
		t.Run(op.name, func(t *testing.T) {
			u := &useCase{}
			o := operationOptions(t, u, op)
			checks := 0
			o.Check = func(_ context.Context, e authority.Expected) (authority.Decision, error) {
				checks++
				if u.inputs != 0 || e.Profile.Audience() != op.audience || e.Profile.Scope() != op.scope {
					t.Error("the authority check came late or was asked about another operation")
				}
				return authority.Decision{MemberID: e.Subject, PolicyRevision: "7"}, nil
			}
			gate := openGate(t, o)

			err := op.call(context.Background(), gate, op.request(t), u)
			if err != nil || checks != 1 || u.inputs != 1 || len(u.owners) != 1 {
				t.Fatalf("the allowed operation did not run once: checks %d, %+v, %v", checks, u, err)
			}
			if u.owners[0] != verifiedOwner || op.writes && u.revision != 7 {
				t.Fatalf("the owner or revision did not come from the authority decision: %+v", u)
			}
		})
	}
}

func TestOperationNeedsItsOwnPermission(t *testing.T) {
	for i, op := range operations {
		t.Run(op.name, func(t *testing.T) {
			var others []operation
			for j, other := range operations {
				if j != i && other.scope != op.scope {
					others = append(others, other)
				}
			}
			u := &useCase{}
			o := operationOptions(t, u, others...)
			o.Check = unexpectedCheck(t)
			gate := openGate(t, o)

			err := op.call(context.Background(), gate, op.request(t), u)
			if !errors.Is(err, owneradmission.ErrForbidden) || u.inputs != 0 || len(u.owners) != 0 {
				t.Fatalf("every other permission together opened the operation: %+v, %v", u, err)
			}
		})
	}
}

func TestOperationNeedsATokenOfItsOwnScope(t *testing.T) {
	requests := make([]owneradmission.Request, len(operations))
	for i, op := range operations {
		requests[i] = op.request(t)
	}

	for _, op := range operations {
		t.Run(op.name, func(t *testing.T) {
			u := &useCase{}
			o := operationOptions(t, u, operations...)
			o.Check = unexpectedCheck(t)
			gate := openGate(t, o)

			for i, other := range operations {
				if other.scope == op.scope {
					continue
				}
				err := op.call(context.Background(), gate, requests[i], u)
				if want := otherScopeError(op, other); !errors.Is(err, want) || u.inputs != 0 || len(u.owners) != 0 {
					t.Fatalf("the token of %q: got %v, want %v, %+v", other.name, err, want, u)
				}
			}
		})
	}
}

// otherScopeError is what op answers to a verified token of other. A deletion refuses a token
// of its own audience as a missing permission; every other mismatch is an invalid delegation.
func otherScopeError(op, other operation) error {
	switch op.name {
	case "delete Book", "delete Account", "delete artifact", "delete ImportSession":
		if other.audience == op.audience {
			return owneradmission.ErrForbidden
		}
	}
	return owneradmission.ErrDelegation
}

func TestOperationPermissionNeedsItsUseCaseAndTheCoreCaller(t *testing.T) {
	for _, op := range operations {
		if op.remove == nil {
			continue
		}
		t.Run(op.name, func(t *testing.T) {
			o := operationOptions(t, &useCase{}, op)
			op.remove(&o)
			if _, err := delegation.New(o); !errors.Is(err, owneradmission.ErrConfig) {
				t.Fatal("a permission without its use case was accepted", err)
			}

			if op.audience == readAudience {
				return // The metadata reads are not limited to one service.
			}
			o = operationOptions(t, &useCase{}, op)
			o.Callers[0].ID = "gateway"
			if _, err := delegation.New(o); !errors.Is(err, owneradmission.ErrConfig) {
				t.Fatal("another service received the permission", err)
			}
		})
	}
}

func TestDeniedMemberNeverReachesTheInput(t *testing.T) {
	for _, op := range operations {
		t.Run(op.name, func(t *testing.T) {
			u := &useCase{}
			o := operationOptions(t, u, op)
			o.Check = func(context.Context, authority.Expected) (authority.Decision, error) {
				return authority.Decision{}, owneradmission.ErrMemberDenied
			}
			gate := openGate(t, o)

			err := op.call(context.Background(), gate, op.request(t), u)
			if !errors.Is(err, owneradmission.ErrMemberDenied) || u.inputs != 0 || len(u.owners) != 0 {
				t.Fatalf("a denied Member reached the operation: %+v, %v", u, err)
			}
		})
	}
}

func unexpectedCheck(t *testing.T) authority.Check {
	return func(context.Context, authority.Expected) (authority.Decision, error) {
		t.Error("a refused request reached the authority")
		return authority.Decision{}, owneradmission.ErrAuthorityUnavailable
	}
}
