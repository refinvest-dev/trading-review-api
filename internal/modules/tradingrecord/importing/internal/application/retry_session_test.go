package application

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importretry"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
)

type fakeRetryStore struct {
	*fakeValidationStore
	retryable bool
	previous  normalizationrun.PreviousRun
}

func (f *fakeRetryStore) FailureRetryable(context.Context, port.ValidationScope) (bool, error) {
	return f.retryable, f.step("retryable")
}

func (f *fakeRetryStore) LoadFailedRun(context.Context, port.ValidationScope) (normalizationrun.PreviousRun, error) {
	return f.previous, f.step("previous")
}

// newFailedStore holds a Session whose first Run, admitted by the real validation, has failed.
func newFailedStore(t *testing.T) *fakeRetryStore {
	t.Helper()
	const terms = `[{"instrumentId":"BTCUSDT","instrumentTermsVersion":"TERMS_V1"}]`
	first := newFakeStore()
	first.pins.InstrumentsJSON = terms
	if _, err := newRig(t, first, true).validate.Execute(context.Background(), validateCommand()); err != nil {
		t.Fatal(err)
	}
	a := first.admitted

	store := &fakeRetryStore{fakeValidationStore: newFakeStore(), retryable: true, previous: normalizationrun.PreviousRun{
		ID: a.RunID,
		StoredRun: normalizationrun.StoredRun{BookID: vBook, SessionID: vSession, InputFingerprint: a.InputFingerprint,
			InputJSON: a.InputJSON, IdentityJSON: a.InputIdentityJSON, InstrumentTermsJSON: a.InstrumentTermsJSON},
		LogicalKey: a.LogicalKey, TargetVersionSetJSON: a.TargetVersionSetJSON, DataPolicyVersion: a.DataPolicyVersion,
		Generation: a.Generation, ResultPin: a.ResultPin,
	}}
	store.pins.InstrumentsJSON = terms
	store.scope.Status, store.scope.ActiveRunID = domain.ProcessingFailed, a.RunID
	return store
}

const newRunID = "22222222-2222-4333-8444-555555555555"

func newTestRetrier(t *testing.T, store *fakeRetryStore, supported bool) *Retrier {
	t.Helper()
	retrier, err := NewRetrier(
		func(ctx context.Context, _ ident.OwnerID, _ int64, fn func(context.Context, port.ImportRetryStore) error) error {
			return fn(ctx, store)
		},
		func(pinport.NativeOrigin, domain.Policy, string) bool { return supported },
		normalizationrun.RetryPolicy{Version: "RETRY_V2", MaxAttempts: 3, MaxElapsed: time.Hour, InitialDelay: time.Second, MaxDelay: time.Minute, Jitter: "FULL_JITTER"},
		normalizationrun.DeliveryPolicy{MaxAcceptedPayloadBytes: 1024},
		func() time.Time { return vNow },
		func() (ValidationIDs, error) {
			return ValidationIDs{RunID: newRunID, DispatchID: "33333333-8888-4777-8666-555555555555", AttemptToken: "44444444-bbbb-4ccc-8ddd-eeeeeeeeeeee"}, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	return retrier
}

func retryCommand() importretry.Command {
	return importretry.Command{OwnerID: vOwner, MemberRevision: 3, SessionID: vSession, Key: "retry-key"}
}

func (f *fakeRetryStore) mustNotWrite(t *testing.T) {
	t.Helper()
	if wasCalled(f.fakeValidationStore, "insert") || wasCalled(f.fakeValidationStore, "complete") {
		t.Fatalf("a refused retry wrote: %v", f.calls)
	}
}

func TestRetryAdmitsARunThatFollowsTheFailedOne(t *testing.T) {
	store := newFailedStore(t)
	view, err := newTestRetrier(t, store, true).Execute(context.Background(), retryCommand())
	if err != nil || view.Status != "VALIDATING" {
		t.Fatal(view, err)
	}

	want := "book,scope,claim,artifacts,retryable,pins,previous,insert,complete,view"
	if got := strings.Join(store.calls, ","); got != want {
		t.Fatalf("order of decisions: %s", got)
	}
	a := store.admitted
	if a.RetryOfRunID != store.previous.ID || a.RunID != newRunID || a.LogicalKey != store.previous.LogicalKey ||
		a.ResultPin != store.previous.ResultPin || a.RetryPolicyVersion != "RETRY_V2" || !a.CreatedAt.Equal(vNow) {
		t.Fatalf("%+v", a)
	}
}

// ADR-110 fixes which answer wins when several reasons hold.
func TestRetryAnswersTheFirstReasonOnly(t *testing.T) {
	expired := func(s *fakeRetryStore) { s.rows[0].RawExpiresAt = vNow }
	cleaned := func(s *fakeRetryStore) { s.rows[1].Retention = "DELETED" }
	refused := func(s *fakeRetryStore) { s.retryable = false }
	other := func(s *fakeRetryStore) { s.rows[1].SHA256 = hex64("d") }

	for _, tc := range []struct {
		name      string
		supported bool
		want      error
		change    []func(*fakeRetryStore)
	}{
		{"expired before everything", false, importretry.ErrArtifactExpired, []func(*fakeRetryStore){expired, cleaned, refused, other}},
		{"deleted before not retryable", false, importretry.ErrArtifactDeleted, []func(*fakeRetryStore){cleaned, refused, other}},
		{"not retryable before unsupported", false, importretry.ErrStateConflict, []func(*fakeRetryStore){refused, other}},
		{"unsupported before changed input", false, importretry.ErrVersionUnavailable, []func(*fakeRetryStore){other}},
		{"changed input", true, importretry.ErrIdentityConflict, []func(*fakeRetryStore){other}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newFailedStore(t)
			for _, change := range tc.change {
				change(store)
			}
			if _, err := newTestRetrier(t, store, tc.supported).Execute(context.Background(), retryCommand()); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			store.mustNotWrite(t)
		})
	}
}

func TestRetryReadsRawUntilTheInstantItExpires(t *testing.T) {
	store := newFailedStore(t)
	store.rows[0].RawExpiresAt = vNow.Add(time.Nanosecond)
	if _, err := newTestRetrier(t, store, true).Execute(context.Background(), retryCommand()); err != nil {
		t.Fatal(err)
	}
}

func TestRetryReportsDamagedRowsAsIntegrity(t *testing.T) {
	for name, change := range map[string]func(*fakeRetryStore){
		"missing role":          func(s *fakeRetryStore) { s.rows = s.rows[:1] },
		"no artifacts":          func(s *fakeRetryStore) { s.rows = nil },
		"doubled role":          func(s *fakeRetryStore) { s.rows[0].Role = s.rows[1].Role },
		"third row":             func(s *fakeRetryStore) { s.rows = append(s.rows, s.rows[0]) },
		"unusable dialect":      func(s *fakeRetryStore) { s.rows[0].DialectCandidate = "OTHER" },
		"position mode":         func(s *fakeRetryStore) { s.scope.BookMode = "HEDGE" },
		"empty review timezone": func(s *fakeRetryStore) { s.scope.ReviewTimezone = "" },
		"pins apart from Session": func(s *fakeRetryStore) {
			s.pins.VersionsJSON = `{"v":"2"}`
		},
		"previous logical key": func(s *fakeRetryStore) { s.previous.LogicalKey = hex64("9") },
		"previous identity":    func(s *fakeRetryStore) { s.previous.IdentityJSON = "" },
	} {
		t.Run(name, func(t *testing.T) {
			store := newFailedStore(t)
			change(store)
			if _, err := newTestRetrier(t, store, true).Execute(context.Background(), retryCommand()); !errors.Is(err, importretry.ErrIntegrity) {
				t.Fatalf("got %v, want ErrIntegrity", err)
			}
			store.mustNotWrite(t)
		})
	}
}

// A committed key is answered from the Session as it is now, whatever has happened to the raw files since.
func TestRetryReplayChecksOnlyTheMapping(t *testing.T) {
	fingerprint := normalizationrun.RetryFingerprint(vSession)
	for _, status := range []domain.Status{domain.Validating, domain.ProcessingFailed, domain.Accepted, domain.Rejected} {
		store := newFailedStore(t)
		store.scope.Status, store.rows, store.retryable = status, nil, false
		store.claim = port.ValidationClaim{SessionID: vSession, Fingerprint: fingerprint}
		if _, err := newTestRetrier(t, store, false).Execute(context.Background(), retryCommand()); err != nil {
			t.Fatal(status, err)
		}
		if got := strings.Join(store.calls, ","); got != "book,scope,claim,view" {
			t.Fatal(status, got)
		}
	}

	for name, tc := range map[string]struct {
		claim port.ValidationClaim
		want  error
	}{
		"other Session":   {port.ValidationClaim{SessionID: vSession + 1, Fingerprint: normalizationrun.RetryFingerprint(vSession + 1)}, importretry.ErrPayloadConflict},
		"damaged mapping": {port.ValidationClaim{SessionID: vSession + 1, Fingerprint: fingerprint}, importretry.ErrIntegrity},
		"no resource":     {port.ValidationClaim{Fingerprint: fingerprint}, importretry.ErrIntegrity},
	} {
		store := newFailedStore(t)
		store.claim = tc.claim
		if _, err := newTestRetrier(t, store, true).Execute(context.Background(), retryCommand()); !errors.Is(err, tc.want) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestRetryOfASessionThatIsNotFailed(t *testing.T) {
	joined := newFailedStore(t)
	joined.scope.Status = domain.Validating
	if _, err := newTestRetrier(t, joined, true).Execute(context.Background(), retryCommand()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(joined.calls, ","); got != "book,scope,claim,active,complete,view" {
		t.Fatal("a new key on a running Session records the key only:", got)
	}

	for _, tc := range []struct {
		status  domain.Status
		current bool
	}{{domain.Validating, false}, {domain.Received, true}, {domain.Accepted, true}, {domain.Rejected, true}} {
		store := newFailedStore(t)
		store.scope.Status, store.current = tc.status, tc.current
		if _, err := newTestRetrier(t, store, true).Execute(context.Background(), retryCommand()); !errors.Is(err, importretry.ErrStateConflict) {
			t.Fatalf("%s: %v", tc.status, err)
		}
		store.mustNotWrite(t)
	}
}

func TestRetryRefusesAClockBehindTheSession(t *testing.T) {
	store := newFailedStore(t)
	store.scope.UpdatedAt = vNow.Add(time.Second)
	if _, err := newTestRetrier(t, store, true).Execute(context.Background(), retryCommand()); !errors.Is(err, importretry.ErrUnavailable) {
		t.Fatal(err)
	}
	store.mustNotWrite(t)
}

func TestRetryStopsAtTheFirstStoreError(t *testing.T) {
	failure := errors.New("store")
	for _, step := range []string{"book", "scope", "claim", "artifacts", "retryable", "pins", "previous", "insert", "complete", "view"} {
		store := newFailedStore(t)
		store.fail[step] = failure
		view, err := newTestRetrier(t, store, true).Execute(context.Background(), retryCommand())
		if !errors.Is(err, failure) || view.ID != "" || store.calls[len(store.calls)-1] != step {
			t.Fatalf("%s: %v after %v", step, err, store.calls)
		}
	}
}

func TestRetryRefusesACommandBeforeTheTransaction(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*importretry.Command)
		want   error
	}{
		"owner":    {func(c *importretry.Command) { c.OwnerID = 0 }, importretry.ErrInvalidArgument},
		"revision": {func(c *importretry.Command) { c.MemberRevision = 0 }, importretry.ErrInvalidArgument},
		"session":  {func(c *importretry.Command) { c.SessionID = -1 }, importretry.ErrInvalidArgument},
		"key":      {func(c *importretry.Command) { c.Key = "" }, importretry.ErrInvalidKey},
	} {
		store := newFailedStore(t)
		cmd := retryCommand()
		tc.change(&cmd)
		if _, err := newTestRetrier(t, store, true).Execute(context.Background(), cmd); !errors.Is(err, tc.want) || len(store.calls) != 0 {
			t.Fatalf("%s: %v %v", name, err, store.calls)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	store := newFailedStore(t)
	if _, err := newTestRetrier(t, store, true).Execute(ctx, retryCommand()); !errors.Is(err, context.Canceled) || len(store.calls) != 0 {
		t.Fatal(err, store.calls)
	}
	var none *Retrier
	if _, err := none.Execute(context.Background(), retryCommand()); !errors.Is(err, importretry.ErrUnavailable) {
		t.Fatal(err)
	}
}
