package normalization

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
)

var now = time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

type fakeGrants struct {
	source                persistence.ArtifactGrantSource
	found, locked, insert bool
	loadErr, commitErr    error
	recorded              []persistence.ArtifactGrantRecord
	consumed              persistence.ConsumedArtifactGrant
	consumeFound          bool
	consumedHashes        []string
}

func (f *fakeGrants) LoadGrantSource(context.Context, persistence.ArtifactGrantBinding) (persistence.ArtifactGrantSource, bool, error) {
	return f.source, f.found, f.loadErr
}
func (f *fakeGrants) LockGrantParents(context.Context, persistence.ArtifactGrantBinding) (bool, error) {
	return f.locked, nil
}
func (f *fakeGrants) InsertGrant(_ context.Context, record persistence.ArtifactGrantRecord) (bool, error) {
	f.recorded = append(f.recorded, record)
	return f.insert, nil
}
func (f *fakeGrants) ConsumeGrant(_ context.Context, hash string, _ time.Time) (persistence.ConsumedArtifactGrant, bool, error) {
	f.consumedHashes = append(f.consumedHashes, hash)
	return f.consumed, f.consumeFound, nil
}

type fakeObjects struct {
	exists  bool
	readErr error
}

func (f fakeObjects) Exists(context.Context, string) (bool, error) { return f.exists, nil }
func (f fakeObjects) Read(context.Context, storage.RawReadRequest) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("data")), f.readErr
}

type fakeTokens struct{}

func (fakeTokens) Issue() (string, string, error)       { return "hash", "https://host/token", nil }
func (fakeTokens) VerifiedHash(t string) (string, bool) { return "hash", t == "token" }

func command() artifactgrant.IssueCommand {
	return artifactgrant.IssueCommand{
		DispatchID: "00000000-0000-4000-8000-000000000001", AttemptToken: "00000000-0000-4000-8000-000000000002",
		SessionID: 101, DeletionGeneration: 3,
		Artifact: artifactgrant.Artifact{ID: 801, Role: "TRADE_HISTORY", SHA256: strings.Repeat("a", 64), ByteSize: 4, ContentType: "text/csv"},
	}
}

func liveGrants() *fakeGrants {
	a := command().Artifact
	return &fakeGrants{found: true, locked: true, insert: true, source: persistence.ArtifactGrantSource{
		ObjectKey: "object", Role: a.Role, SHA256: a.SHA256, ByteSize: a.ByteSize, ContentType: a.ContentType,
		RawExpiresAt: now.Add(time.Hour),
	}}
}

func issue(t *testing.T, grants *fakeGrants, objects fakeObjects, input artifactgrant.IssueCommand) (artifactgrant.Grant, error) {
	t.Helper()
	issuer, err := NewIssuer(grants, objects, fakeTokens{}, func(ctx context.Context, fn func(context.Context, persistence.ArtifactGrantStore) error) error {
		if err := fn(ctx, grants); err != nil {
			return err
		}
		return grants.commitErr
	}, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	return issuer.Execute(t.Context(), input)
}

func TestIssueRecordsAShortGrantCappedByRawExpiry(t *testing.T) {
	grants := liveGrants()
	got, err := issue(t, grants, fakeObjects{exists: true}, command())
	if err != nil || got.AccessURI != "https://host/token" || !got.ExpiresAt.Equal(now.Add(4*time.Minute+30*time.Second)) {
		t.Fatal(got.ExpiresAt, err)
	}
	if len(grants.recorded) != 1 || grants.recorded[0].TokenHash != "hash" || !grants.recorded[0].ExpiresAt.Equal(got.ExpiresAt) {
		t.Fatal("recorded grant differs from the returned one")
	}

	grants = liveGrants()
	grants.source.RawExpiresAt = now.Add(time.Minute)
	got, err = issue(t, grants, fakeObjects{exists: true}, command())
	if err != nil || !got.ExpiresAt.Equal(now.Add(time.Minute)) {
		t.Fatal("grant outlives the raw artifact", got.ExpiresAt, err)
	}
}

func TestIssueSeparatesEveryRefusal(t *testing.T) {
	cases := map[string]struct {
		change  func(*fakeGrants, *fakeObjects, *artifactgrant.IssueCommand)
		want    error
		records int
	}{
		"conditions lost":     {func(g *fakeGrants, _ *fakeObjects, _ *artifactgrant.IssueCommand) { g.found = false }, artifactgrant.ErrNotIssuable, 0},
		"expired at boundary": {func(g *fakeGrants, _ *fakeObjects, _ *artifactgrant.IssueCommand) { g.source.RawExpiresAt = now }, artifactgrant.ErrSourceExpired, 0},
		"digest differs": {func(g *fakeGrants, _ *fakeObjects, _ *artifactgrant.IssueCommand) {
			g.source.SHA256 = strings.Repeat("b", 64)
		}, artifactgrant.ErrIdentityConflict, 0},
		"object absent before expiry": {func(_ *fakeGrants, o *fakeObjects, _ *artifactgrant.IssueCommand) { o.exists = false }, artifactgrant.ErrSourceMissing, 0},
		"parents gone at record":      {func(g *fakeGrants, _ *fakeObjects, _ *artifactgrant.IssueCommand) { g.locked = false }, artifactgrant.ErrNotIssuable, 0},
		"condition changed at insert": {func(g *fakeGrants, _ *fakeObjects, _ *artifactgrant.IssueCommand) { g.insert = false }, artifactgrant.ErrNotIssuable, 1},
		"commit unknown":              {func(g *fakeGrants, _ *fakeObjects, _ *artifactgrant.IssueCommand) { g.commitErr = errors.New("lost") }, artifactgrant.ErrUnavailable, 1},
		"load failed":                 {func(g *fakeGrants, _ *fakeObjects, _ *artifactgrant.IssueCommand) { g.loadErr = errors.New("db") }, artifactgrant.ErrUnavailable, 0},
		"bad dispatch id":             {func(_ *fakeGrants, _ *fakeObjects, c *artifactgrant.IssueCommand) { c.DispatchID = "x" }, artifactgrant.ErrInvalidArgument, 0},
	}
	for name, tc := range cases {
		grants, objects, input := liveGrants(), fakeObjects{exists: true}, command()
		tc.change(grants, &objects, &input)
		got, err := issue(t, grants, objects, input)
		if !errors.Is(err, tc.want) || got.AccessURI != "" || len(grants.recorded) != tc.records {
			t.Errorf("%s: %v, records=%d", name, err, len(grants.recorded))
		}
	}
}

func TestRedeemConsumesOnlySignedTokensAndNeverRevivesAGrant(t *testing.T) {
	grants := &fakeGrants{consumeFound: true, consumed: persistence.ConsumedArtifactGrant{ByteSize: 4, ContentType: "text/csv"}}
	redeem := func(objects fakeObjects, token string) (artifactgrant.Download, error) {
		redeemer, err := NewRedeemer(grants, objects, fakeTokens{}, func() time.Time { return now })
		if err != nil {
			t.Fatal(err)
		}
		return redeemer.Execute(t.Context(), token)
	}

	if _, err := redeem(fakeObjects{}, "forged"); !errors.Is(err, artifactgrant.ErrNotFound) || len(grants.consumedHashes) != 0 {
		t.Fatal("unsigned token reached storage", err)
	}
	download, err := redeem(fakeObjects{}, "token")
	if err != nil || download.ByteSize != 4 || download.ContentType != "text/csv" {
		t.Fatal(err)
	}
	if _, err := redeem(fakeObjects{readErr: errors.New("disk")}, "token"); !errors.Is(err, artifactgrant.ErrUnavailable) {
		t.Fatal(err)
	}
	if len(grants.consumedHashes) != 2 {
		t.Fatal("consumption was not committed before reading")
	}
	grants.consumeFound = false
	if _, err := redeem(fakeObjects{}, "token"); !errors.Is(err, artifactgrant.ErrNotFound) {
		t.Fatal(err)
	}
}
