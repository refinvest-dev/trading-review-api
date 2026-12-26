package application

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/port"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
)

// issueSteps are the calls of one successful issue: a transaction that checks, the files and tokens outside
// any transaction, and a transaction that checks again and records.
var issueSteps = []string{
	"check: load run", "check: lock parents", "check: lock run", "check: attempt", "check: binding", "check: files",
	"check: commit",
	"present ledgerRevisionContent", "present reconciliationManifest", "token 1", "token 2",
	"record: load run", "record: lock parents", "record: lock run", "record: attempt", "record: binding", "record: files",
	"record: clock", "record: insert ledgerRevisionContent", "record: insert reconciliationManifest",
	"record: commit",
}

var databaseTime = time.Date(2026, 12, 26, 1, 2, 3, 456789123, time.UTC)

// issueWorld is everything Issuer uses, for one Run that allows its grants.
type issueWorld struct {
	port.GrantStore // Issuing calls no other method.

	run     domain.Run
	parents record.Source
	attempt string
	sent    bool
	binding port.Binding
	bound   bool
	files   []port.File
	lost    string // the role whose file is not on disk

	fail         map[string]error // by step
	beforeRecord func(*issueWorld)

	transactions []string // the names of those still to come
	current      string
	steps        []string
	inserted     []port.Grant
	recorded     []port.Grant
	tokens       int
}

func issuableWorld() *issueWorld {
	return &issueWorld{
		run: domain.Run{
			ID: 7, OwnerID: 3, BookID: 4, SessionID: 5, RevisionID: "revision", LedgerContentHash: "ledger",
			ManifestHash: "manifest", Status: domain.StatusPending,
		},
		parents: record.Source{BookID: 4, SessionID: 5, LedgerContentHash: "ledger", ManifestHash: "manifest"},
		attempt: "attempt", sent: true,
		binding: port.Binding{LedgerReferenceID: "ledger-reference", ManifestReferenceID: "manifest-reference"},
		bound:   true,
		files: []port.File{
			{RevisionID: "revision", Role: port.LedgerRole, MediaType: "ledger/type", ByteSize: 10, SHA256: "ledger-sha"},
			{RevisionID: "revision", Role: port.ManifestRole, MediaType: "manifest/type", ByteSize: 20, SHA256: "manifest-sha"},
		},
		fail:         map[string]error{},
		transactions: []string{"check", "record"},
	}
}

func issueCommand() inputgrant.IssueCommand {
	return inputgrant.IssueCommand{RunID: 7, AttemptToken: "attempt"}
}

func (w *issueWorld) issue(t *testing.T, ctx context.Context, command inputgrant.IssueCommand) (inputgrant.Grants, error) {
	t.Helper()
	issuer, err := NewIssuer(w.withTx, w, w)
	if err != nil {
		t.Fatal(err)
	}

	return issuer.Execute(ctx, command)
}

// mustRefuse expects exactly want, so an error that wraps a cause fails, and nothing returned or recorded.
func (w *issueWorld) mustRefuse(t *testing.T, ctx context.Context, command inputgrant.IssueCommand, want error) {
	t.Helper()
	grants, err := w.issue(t, ctx, command)
	if err != want || grants != (inputgrant.Grants{}) || len(w.recorded) != 0 {
		t.Fatalf("error %v, want %v; %d recorded after %q", err, want, len(w.recorded), w.steps)
	}
}

func (w *issueWorld) step(name string) error {
	if w.current != "" {
		name = w.current + ": " + name
	}
	w.steps = append(w.steps, name)

	return w.fail[name]
}

func (w *issueWorld) withTx(ctx context.Context,
	fn func(context.Context, port.GrantStore, record.LockSource) error,
) error {
	w.current, w.transactions, w.inserted = w.transactions[0], w.transactions[1:], nil
	defer func() { w.current = "" }()
	if w.current == "record" && w.beforeRecord != nil {
		w.beforeRecord(w)
	}

	if err := fn(ctx, w, w.lockParents); err != nil {
		return err
	}
	if err := w.step("commit"); err != nil {
		return err
	}
	w.recorded = append(w.recorded, w.inserted...)

	return nil
}

func (w *issueWorld) lockParents(_ context.Context, ownerID int64, revisionID string) (record.Source, error) {
	if ownerID != w.run.OwnerID || revisionID != w.run.RevisionID {
		return record.Source{}, record.ErrNotFound
	}

	return w.parents, w.step("lock parents")
}

func (w *issueWorld) LoadRun(_ context.Context, runID int64) (domain.Run, bool, error) {
	return w.run, w.run.ID == runID, w.step("load run")
}

func (w *issueWorld) LockRun(_ context.Context, runID int64) (domain.Run, bool, error) {
	return w.run, w.run.ID == runID, w.step("lock run")
}

func (w *issueWorld) SentAttempt(context.Context, int64) (string, bool, error) {
	return w.attempt, w.sent, w.step("attempt")
}

func (w *issueWorld) LoadBinding(context.Context, int64) (port.Binding, bool, error) {
	return w.binding, w.bound, w.step("binding")
}

func (w *issueWorld) ListFiles(context.Context, string) ([]port.File, error) {
	return w.files, w.step("files")
}

func (w *issueWorld) Now(context.Context) (time.Time, error) { return databaseTime, w.step("clock") }

func (w *issueWorld) InsertGrant(_ context.Context, grant port.Grant) error {
	w.inserted = append(w.inserted, grant)

	return w.step("insert " + grant.Role)
}

func (w *issueWorld) Present(_ context.Context, file port.File) (bool, error) {
	return file.Role != w.lost, w.step("present " + file.Role)
}

func (*issueWorld) Read(context.Context, port.File) ([]byte, error) {
	panic("issuing reads no content")
}

func (w *issueWorld) Issue() (hash, accessURI string, err error) {
	w.tokens++

	return fmt.Sprint("hash-", w.tokens), fmt.Sprint("uri-", w.tokens), w.step(fmt.Sprint("token ", w.tokens))
}

func (*issueWorld) VerifiedHash(string) (string, bool) { panic("issuing verifies no token") }

func TestIssueRecordsTheGrantsItReturns(t *testing.T) {
	expires := databaseTime.Add(inputgrant.Lifetime).Truncate(time.Microsecond)
	wantGrants := inputgrant.Grants{
		LedgerRevisionContent: inputgrant.Grant{
			CoreReferenceID: "ledger-reference", MediaType: "ledger/type", ByteSize: 10, SHA256: "ledger-sha", AccessURI: "uri-1",
		},
		ReconciliationManifest: inputgrant.Grant{
			CoreReferenceID: "manifest-reference", MediaType: "manifest/type", ByteSize: 20, SHA256: "manifest-sha", AccessURI: "uri-2",
		},
		ExpiresAt: expires,
	}

	for _, status := range []string{domain.StatusPending, domain.StatusRunning} {
		t.Run(status, func(t *testing.T) {
			w := issuableWorld()
			w.run.Status = status
			w.attempt = strings.Repeat("a", 128) // the longest one
			command := issueCommand()
			command.AttemptToken = w.attempt

			grants, err := w.issue(t, context.Background(), command)
			if err != nil || grants != wantGrants {
				t.Fatalf("grants = %+v, %v", grants, err)
			}

			ledger := port.Grant{
				TokenHash: "hash-1", RunID: 7, RevisionID: "revision", Role: port.LedgerRole, SHA256: "ledger-sha",
				AttemptToken: w.attempt, CreatedAt: databaseTime, ExpiresAt: expires,
			}
			manifest := ledger
			manifest.TokenHash, manifest.Role, manifest.SHA256 = "hash-2", port.ManifestRole, "manifest-sha"
			if !slices.Equal(w.recorded, []port.Grant{ledger, manifest}) {
				t.Fatalf("recorded = %+v", w.recorded)
			}
			if !slices.Equal(w.steps, issueSteps) {
				t.Fatalf("steps = %q", w.steps)
			}
		})
	}
}

func TestIssueRefusesAnUnusableCommandBeforeAnyCall(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*inputgrant.IssueCommand)
		want   error
	}{
		"no Run":              {func(c *inputgrant.IssueCommand) { c.RunID = 0 }, inputgrant.ErrInvalidArgument},
		"no attempt":          {func(c *inputgrant.IssueCommand) { c.AttemptToken = "" }, inputgrant.ErrInvalidArgument},
		"long attempt":        {func(c *inputgrant.IssueCommand) { c.AttemptToken = strings.Repeat("a", 129) }, inputgrant.ErrInvalidArgument},
		"attempt not UTF-8":   {func(c *inputgrant.IssueCommand) { c.AttemptToken = "\xff" }, inputgrant.ErrInvalidArgument},
		"negative generation": {func(c *inputgrant.IssueCommand) { c.DeletionGeneration = -1 }, inputgrant.ErrInvalidArgument},
		"blocked generation":  {func(c *inputgrant.IssueCommand) { c.DeletionGeneration = 1 }, inputgrant.ErrNotIssuable},
	} {
		t.Run(name, func(t *testing.T) {
			w, command := issuableWorld(), issueCommand()
			tc.change(&command)

			w.mustRefuse(t, context.Background(), command, tc.want)
			if len(w.steps) != 0 {
				t.Fatalf("steps = %q", w.steps)
			}
		})
	}
}

// Whatever stops a grant stops it at the first look and also when it happens while the files are checked.
func TestIssueChecksEveryConditionInBothTransactions(t *testing.T) {
	refusedBy := func(err error) func(*issueWorld) {
		return func(w *issueWorld) {
			w.fail["check: lock parents"] = fmt.Errorf("parents: %w", err)
			w.fail["record: lock parents"] = w.fail["check: lock parents"]
		}
	}

	for name, change := range map[string]func(*issueWorld){
		"Run gone":           func(w *issueWorld) { w.run.ID = 0 },
		"Run failed":         func(w *issueWorld) { w.run.Status = domain.StatusFailed },
		"Run completed":      func(w *issueWorld) { w.run.Status = domain.StatusCompleted },
		"other manifest":     func(w *issueWorld) { w.parents.ManifestHash = "other" },
		"parents not found":  refusedBy(record.ErrNotFound),
		"parents deleted":    refusedBy(record.ErrDeleted),
		"parents do not fit": refusedBy(record.ErrIntegrity),
		"create not sent":    func(w *issueWorld) { w.sent = false },
		"other attempt":      func(w *issueWorld) { w.attempt = "other" },
		"no binding":         func(w *issueWorld) { w.bound = false },
		"no ledger row":      func(w *issueWorld) { w.files = w.files[1:] },
		"no manifest row":    func(w *issueWorld) { w.files = w.files[:1] },
	} {
		t.Run(name+" at the first look", func(t *testing.T) {
			w := issuableWorld()
			change(w)

			w.mustRefuse(t, context.Background(), issueCommand(), inputgrant.ErrNotIssuable)
			if slices.Contains(w.steps, "present "+port.LedgerRole) {
				t.Fatalf("steps = %q", w.steps)
			}
		})
		t.Run(name+" before the grants are recorded", func(t *testing.T) {
			w := issuableWorld()
			w.beforeRecord = change

			w.mustRefuse(t, context.Background(), issueCommand(), inputgrant.ErrNotIssuable)
			if !slices.Contains(w.steps, "token 2") {
				t.Fatalf("steps = %q", w.steps)
			}
		})
	}
}

func TestIssueRefusesAFileThatChangedAfterItWasChecked(t *testing.T) {
	for i, role := range roles {
		for name, change := range map[string]func(*port.File){
			"hash": func(f *port.File) { f.SHA256 = "other" },
			"size": func(f *port.File) { f.ByteSize++ },
		} {
			t.Run(role+" "+name, func(t *testing.T) {
				w := issuableWorld()
				w.beforeRecord = func(w *issueWorld) {
					w.files = slices.Clone(w.files)
					change(&w.files[i])
				}

				w.mustRefuse(t, context.Background(), issueCommand(), inputgrant.ErrNotIssuable)
			})
		}
	}
}

func TestIssueReportsALostFile(t *testing.T) {
	for _, role := range roles {
		t.Run(role, func(t *testing.T) {
			w := issuableWorld()
			w.lost = role

			w.mustRefuse(t, context.Background(), issueCommand(), inputgrant.ErrInputMissing)
			if last := w.steps[len(w.steps)-1]; last != "present "+role {
				t.Fatalf("steps = %q", w.steps)
			}
		})
	}
}

// A failure is never reported as a lost file, which would start a rebuild of the input.
func TestIssueStopsAtAFailureAndHidesItsCause(t *testing.T) {
	for i, step := range issueSteps {
		t.Run(step, func(t *testing.T) {
			w := issuableWorld()
			w.fail[step] = errors.New("driver secret")

			w.mustRefuse(t, context.Background(), issueCommand(), inputgrant.ErrUnavailable)
			if !slices.Equal(w.steps, issueSteps[:i+1]) {
				t.Fatalf("steps = %q", w.steps)
			}
		})
	}
}

func TestIssueReportsTheEndOfTheRequest(t *testing.T) {
	for _, step := range []string{"check: load run", "present " + port.LedgerRole, "record: commit"} {
		t.Run(step, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			w := issuableWorld()
			w.fail[step] = fmt.Errorf("driver secret: %w", ctx.Err())

			w.mustRefuse(t, ctx, issueCommand(), context.Canceled)
		})
	}
}
