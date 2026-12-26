package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/port"
)

// issueSteps are the calls of one successful issue. The last three run in the transaction.
var issueSteps = []string{
	"load source", "clock 1", "find object", "token", "clock 2", "lock parents", "insert grant", "commit",
}

// issueSpy is everything Issuer uses. It notes each call and can fail at one of them.
type issueSpy struct {
	source port.ArtifactGrantSource
	fail   map[string]error // by step

	steps    []string
	clocks   int
	inserted []port.ArtifactGrantRecord
	recorded []port.ArtifactGrantRecord
}

func newIssueSpy() *issueSpy {
	return &issueSpy{source: liveGrants().source, fail: map[string]error{}}
}

func (s *issueSpy) issue(t *testing.T, ctx context.Context, input artifactgrant.IssueCommand) (artifactgrant.Grant, error) {
	t.Helper()
	issuer, err := NewIssuer(s, s, s, s.inTransaction, s.now)
	if err != nil {
		t.Fatal(err)
	}

	return issuer.Execute(ctx, input)
}

// mustRefuse expects exactly want, so an error that wraps a cause fails, and nothing returned or recorded.
func (s *issueSpy) mustRefuse(t *testing.T, ctx context.Context, input artifactgrant.IssueCommand, want error) {
	t.Helper()
	grant, err := s.issue(t, ctx, input)
	if err != want || grant != (artifactgrant.Grant{}) || len(s.recorded) != 0 {
		t.Fatalf("error %v, want %v; %d recorded after %q", err, want, len(s.recorded), s.steps)
	}
}

func (s *issueSpy) step(name string) error {
	s.steps = append(s.steps, name)

	return s.fail[name]
}

func (s *issueSpy) inTransaction(ctx context.Context, fn func(context.Context, port.ArtifactGrantStore) error) error {
	if err := fn(ctx, s); err != nil {
		return err
	}
	if err := s.step("commit"); err != nil {
		return err
	}
	s.recorded = s.inserted

	return nil
}

// now moves one second with each call.
func (s *issueSpy) now() time.Time {
	s.clocks++
	_ = s.step(fmt.Sprint("clock ", s.clocks))

	return now.Add(time.Duration(s.clocks-1) * time.Second)
}

func (s *issueSpy) LoadGrantSource(_ context.Context, binding port.ArtifactGrantBinding) (port.ArtifactGrantSource, bool, error) {
	return s.source, binding == issueBinding(), s.step("load source")
}

func (s *issueSpy) LockGrantParents(_ context.Context, binding port.ArtifactGrantBinding) (bool, error) {
	return binding == issueBinding(), s.step("lock parents")
}

func (s *issueSpy) InsertGrant(_ context.Context, record port.ArtifactGrantRecord) (bool, error) {
	s.inserted = append(s.inserted, record)

	return true, s.step("insert grant")
}

func (s *issueSpy) Exists(_ context.Context, objectKey string) (bool, error) {
	return objectKey == s.source.ObjectKey, s.step("find object")
}

func (*issueSpy) Read(context.Context, storage.RawReadRequest) (io.ReadCloser, error) {
	panic("issuing reads no content")
}

func (s *issueSpy) Issue() (hash, accessURI string, err error) { return "hash", "uri", s.step("token") }

func (*issueSpy) VerifiedHash(string) (string, bool) { panic("issuing verifies no token") }

// issueBinding is what command() binds a grant to.
func issueBinding() port.ArtifactGrantBinding {
	return port.ArtifactGrantBinding{
		DispatchID: "00000000-0000-4000-8000-000000000001", AttemptToken: "00000000-0000-4000-8000-000000000002",
		SessionID: 101, ArtifactID: 801, DeletionGeneration: 3,
	}
}

func TestIssueRecordsTheGrantItReturns(t *testing.T) {
	created := now.Add(time.Second)
	for name, tc := range map[string]struct{ rawExpires, want time.Time }{
		"full lifetime":         {now.Add(time.Hour), created.Add(4*time.Minute + 30*time.Second)},
		"until the raw expires": {now.Add(time.Minute), now.Add(time.Minute)},
		"both end together":     {created.Add(4*time.Minute + 30*time.Second), created.Add(4*time.Minute + 30*time.Second)},
	} {
		t.Run(name, func(t *testing.T) {
			s := newIssueSpy()
			s.source.RawExpiresAt = tc.rawExpires

			grant, err := s.issue(t, t.Context(), command())
			if want := (artifactgrant.Grant{Artifact: command().Artifact, AccessURI: "uri", ExpiresAt: tc.want}); err != nil || grant != want {
				t.Fatalf("grant = %+v, %v", grant, err)
			}
			record := port.ArtifactGrantRecord{
				Binding: issueBinding(), Source: s.source, TokenHash: "hash", CreatedAt: created, ExpiresAt: tc.want,
			}
			if !slices.Equal(s.recorded, []port.ArtifactGrantRecord{record}) {
				t.Fatalf("recorded = %+v", s.recorded)
			}
			if !slices.Equal(s.steps, issueSteps) {
				t.Fatalf("steps = %q", s.steps)
			}
		})
	}
}

func TestIssueRefusesAMalformedCommandBeforeAnyCall(t *testing.T) {
	const id = "00000000-0000-4000-8000-00000000000a"
	for name, change := range map[string]func(*artifactgrant.IssueCommand){
		"no dispatch":           func(c *artifactgrant.IssueCommand) { c.DispatchID = "" },
		"no attempt":            func(c *artifactgrant.IssueCommand) { c.AttemptToken = "" },
		"longer UUID":           func(c *artifactgrant.IssueCommand) { c.DispatchID = id + "0" },
		"UUID without a dash":   func(c *artifactgrant.IssueCommand) { c.DispatchID = strings.Replace(id, "-", "0", 1) },
		"UUID with other digit": func(c *artifactgrant.IssueCommand) { c.DispatchID = strings.Replace(id, "a", "g", 1) },
		"upper case UUID":       func(c *artifactgrant.IssueCommand) { c.DispatchID = strings.ToUpper(id) },
		"no Session":            func(c *artifactgrant.IssueCommand) { c.SessionID = 0 },
		"negative generation":   func(c *artifactgrant.IssueCommand) { c.DeletionGeneration = -1 },
		"no artifact":           func(c *artifactgrant.IssueCommand) { c.Artifact.ID = 0 },
		"no role":               func(c *artifactgrant.IssueCommand) { c.Artifact.Role = "" },
		"short hash":            func(c *artifactgrant.IssueCommand) { c.Artifact.SHA256 = strings.Repeat("a", 63) },
		"no size":               func(c *artifactgrant.IssueCommand) { c.Artifact.ByteSize = 0 },
		"no content type":       func(c *artifactgrant.IssueCommand) { c.Artifact.ContentType = "" },
	} {
		t.Run(name, func(t *testing.T) {
			s, input := newIssueSpy(), command()
			change(&input)

			s.mustRefuse(t, t.Context(), input, artifactgrant.ErrInvalidArgument)
			if len(s.steps) != 0 {
				t.Fatalf("steps = %q", s.steps)
			}
		})
	}
}

// The Worker records an expired source and another artifact as different failures of the Run.
func TestIssueComparesEveryPinnedFactAfterExpiry(t *testing.T) {
	for name, change := range map[string]func(*port.ArtifactGrantSource){
		"role":         func(s *port.ArtifactGrantSource) { s.Role = "POSITION_HISTORY" },
		"hash":         func(s *port.ArtifactGrantSource) { s.SHA256 = strings.Repeat("b", 64) },
		"size":         func(s *port.ArtifactGrantSource) { s.ByteSize++ },
		"content type": func(s *port.ArtifactGrantSource) { s.ContentType = "text/plain" },
	} {
		t.Run(name, func(t *testing.T) {
			s := newIssueSpy()
			change(&s.source)
			s.mustRefuse(t, t.Context(), command(), artifactgrant.ErrIdentityConflict)
			if slices.Contains(s.steps, "find object") {
				t.Fatalf("steps = %q", s.steps)
			}

			expired := newIssueSpy()
			change(&expired.source)
			expired.source.RawExpiresAt = now
			expired.mustRefuse(t, t.Context(), command(), artifactgrant.ErrSourceExpired)
		})
	}
}

// A failure is never reported as a missing object or a refusal.
func TestIssueStopsAtAFailureAndHidesItsCause(t *testing.T) {
	for i, step := range issueSteps {
		if strings.HasPrefix(step, "clock") {
			continue
		}
		t.Run(step, func(t *testing.T) {
			s := newIssueSpy()
			s.fail[step] = errors.New("driver secret")

			s.mustRefuse(t, t.Context(), command(), artifactgrant.ErrUnavailable)
			if !slices.Equal(s.steps, issueSteps[:i+1]) {
				t.Fatalf("steps = %q", s.steps)
			}
		})
	}
}

func TestIssueReturnsARefusalWithoutItsDetails(t *testing.T) {
	s := newIssueSpy()
	s.fail["insert grant"] = fmt.Errorf("driver secret: %w", artifactgrant.ErrNotIssuable)

	s.mustRefuse(t, t.Context(), command(), artifactgrant.ErrNotIssuable)
}

func TestIssueReportsTheEndOfTheRequest(t *testing.T) {
	for _, step := range []string{"load source", "find object", "commit"} {
		t.Run(step, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			s := newIssueSpy()
			s.fail[step] = fmt.Errorf("driver secret: %w", ctx.Err())

			s.mustRefuse(t, ctx, command(), context.Canceled)
		})
	}
}
