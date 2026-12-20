package importing

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

const (
	vOwner   = 7
	vBook    = 1000000000000000001
	vSession = 1000000000000000002
	pinText  = `{"versionSetHash":"` + "e" + `"}`
)

var vNow = time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)

func hex64(c string) string { return strings.Repeat(c, 64) }

func vVersions() importing.Versions {
	return importing.Versions{
		Normalizer: importing.NormalizerVersions{
			TradeHistoryDialectVersion: "TRADE_V1", PositionHistoryDialectVersion: "POSITION_V1", AdapterVersion: "ADAPTER_V1",
			NormalizerVersion: "NORMALIZER_V1", CanonicalSchemaVersion: "CANONICAL_V1", ImplementationDigest: "digest-n", VersionSetHash: hex64("c"),
		},
		Reconstruction: importing.ReconstructionVersions{
			InstrumentTermsVersionByInstrument: map[string]string{"BTCUSDT": "TERMS_V1"},
			ReconstructionPolicyVersion:        "R_V1", ReconciliationVersion: "C_V1", ReviewUnitSchemaVersion: "U_V1",
			EvidenceSchemaVersion: "E_V1", ImplementationDigest: "digest-r", VersionSetHash: hex64("d"),
		},
		VersionSetHash: hex64("e"),
	}
}

type fakeValidationStore struct {
	calls    []string
	scope    persistence.ValidationScope
	claim    persistence.ValidationClaim
	pins     persistence.ValidationPins
	rows     []persistence.ValidationArtifact
	current  bool
	admitted *normalization.Admission
	view     importsession.SessionView
	fail     map[string]error
}

func newFakeStore() *fakeValidationStore {
	return &fakeValidationStore{
		scope: persistence.ValidationScope{
			Owner: vOwner, ID: vSession, BookID: vBook, Status: importing.Received, Generation: 2, Version: 4,
			UpdatedAt: vNow.Add(-time.Hour), SourceTimezone: "Asia/Seoul", ReviewTimezone: "UTC", DeclaredPositionMode: "ONE_WAY",
			DataPolicyVersion: "DATA_POLICY_V1", VersionSetJSON: `{"v":"1"}`, HasNativeOrigin: true,
			Venue: "BINANCE", ProductFamily: "LINEAR_PERPETUAL", SettlementAsset: "USDT", BookMode: "ONE_WAY",
		},
		claim: persistence.ValidationClaim{New: true},
		pins: persistence.ValidationPins{
			Policy: importing.Policy{DataPolicyVersion: "DATA_POLICY_V1"}, Versions: vVersions(), VersionsJSON: `{"v":"1"}`,
			Origin: pinport.NativeOrigin{ProfileID: "profile"}, InstrumentsJSON: `[]`,
		},
		rows: []persistence.ValidationArtifact{
			{ID: 11, Role: "POSITION_HISTORY", ContentType: "text/csv", ByteSize: 101, SHA256: hex64("b"), DialectCandidate: "AUTO", Retention: "ACTIVE", RawExpiresAt: vNow.Add(time.Hour)},
			{ID: 10, Role: "TRADE_HISTORY", ContentType: "text/csv", ByteSize: 100, SHA256: hex64("a"), DialectCandidate: "BINANCE_USDS_TRADE_HISTORY_V1", Retention: "ACTIVE", RawExpiresAt: vNow.Add(time.Hour)},
		},
		current: true, view: importsession.SessionView{ID: "1000000000000000002", Status: "VALIDATING"}, fail: map[string]error{},
	}
}

func (f *fakeValidationStore) step(name string) error {
	f.calls = append(f.calls, name)
	return f.fail[name]
}

func (f *fakeValidationStore) ValidationBook(context.Context, account.OwnerID, importing.ID) (book.ID, error) {
	return f.scope.BookID, f.step("book")
}

func (f *fakeValidationStore) LockValidationScope(context.Context, account.OwnerID, book.ID, importing.ID) (persistence.ValidationScope, error) {
	return f.scope, f.step("scope")
}

func (f *fakeValidationStore) ClaimValidationKey(context.Context, account.OwnerID, string, string) (persistence.ValidationClaim, error) {
	return f.claim, f.step("claim")
}

func (f *fakeValidationStore) ActiveRunIsCurrent(context.Context, persistence.ValidationScope) (bool, error) {
	return f.current, f.step("active")
}

func (f *fakeValidationStore) LoadValidationPins(context.Context, persistence.ValidationScope) (persistence.ValidationPins, error) {
	return f.pins, f.step("pins")
}

func (f *fakeValidationStore) LockValidationArtifacts(context.Context, persistence.ValidationScope) ([]persistence.ValidationArtifact, error) {
	return f.rows, f.step("artifacts")
}

func (f *fakeValidationStore) InsertAdmission(_ context.Context, _ persistence.ValidationScope, a normalization.Admission) error {
	if err := f.step("insert"); err != nil {
		return err
	}
	f.admitted = &a
	return nil
}

func (f *fakeValidationStore) CompleteValidationKey(context.Context, account.OwnerID, string, importing.ID) error {
	return f.step("complete")
}

func (f *fakeValidationStore) ValidationView(context.Context, persistence.ValidationScope, time.Time) (importsession.SessionView, error) {
	return f.view, f.step("view")
}

type validatorRig struct {
	store    *fakeValidationStore
	supports *int
	validate *Validator
}

func newRig(t *testing.T, store *fakeValidationStore, supported bool) validatorRig {
	t.Helper()
	asked := 0
	run := func(ctx context.Context, _ account.OwnerID, _ int64, fn func(context.Context, persistence.ImportValidationStore) error) error {
		return fn(ctx, store)
	}
	validator, err := NewValidator(run,
		func(pinport.NativeOrigin, importing.Policy, string) bool { asked++; return supported },
		normalization.ResultPinV1,
		normalization.RetryPolicy{Version: "RETRY_V1", MaxAttempts: 5, MaxElapsed: 30 * time.Minute, InitialDelay: 2 * time.Second, MaxDelay: time.Minute, Jitter: "FULL_JITTER"},
		normalization.DeliveryPolicy{MaxAcceptedPayloadBytes: 52428800},
		func() time.Time { return vNow },
		func() (ValidationIDs, error) {
			return ValidationIDs{
				RunID: "11111111-2222-4333-8444-555555555555", DispatchID: "99999999-8888-4777-8666-555555555555",
				AttemptToken: "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee",
			}, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	return validatorRig{store: store, supports: &asked, validate: validator}
}

func validateCommand() importvalidate.Command {
	return importvalidate.Command{OwnerID: vOwner, MemberRevision: 3, SessionID: vSession, Key: "validate-key"}
}

func wasCalled(f *fakeValidationStore, name string) bool {
	for _, call := range f.calls {
		if call == name {
			return true
		}
	}
	return false
}

func TestNewAdmissionStoresRunThenCompletesKeyThenReads(t *testing.T) {
	store := newFakeStore()
	rig := newRig(t, store, true)

	view, err := rig.validate.Execute(context.Background(), validateCommand())
	if err != nil || view.Status != "VALIDATING" {
		t.Fatalf("admission failed: %+v %v", view, err)
	}
	want := []string{"book", "scope", "claim", "pins", "artifacts", "insert", "complete", "view"}
	if strings.Join(store.calls, ",") != strings.Join(want, ",") {
		t.Fatalf("lock and write order: %v", store.calls)
	}
	admitted := store.admitted
	if admitted == nil || admitted.Generation != 2 || admitted.CreatedAt != vNow || admitted.TargetVersionSetJSON != `{"v":"1"}` ||
		admitted.DataPolicyVersion != "DATA_POLICY_V1" || admitted.RetryPolicyVersion != "RETRY_V1" {
		t.Fatalf("the Run must be pinned to the stored Session: %+v", admitted)
	}
	if !strings.Contains(admitted.InputJSON, `"artifactId":1000000000000000003`) && !strings.Contains(admitted.InputJSON, `"artifactId":10`) {
		t.Fatalf("input JSON: %s", admitted.InputJSON)
	}
	if strings.Index(admitted.InputJSON, "TRADE_HISTORY") > strings.Index(admitted.InputJSON, "POSITION_HISTORY") {
		t.Fatal("artifacts are stored in role order, trade history first")
	}
	if *rig.supports != 1 {
		t.Fatal("the catalog must be asked exactly once for a new admission")
	}
}

func TestReplayNeverReachesPinsCatalogOrExpiry(t *testing.T) {
	store := newFakeStore()
	fingerprint := normalization.ValidateFingerprint(vSession, "")
	store.claim = persistence.ValidationClaim{SessionID: vSession, Fingerprint: fingerprint}
	store.scope.Status = importing.Accepted
	store.rows = nil
	rig := newRig(t, store, false)

	view, err := rig.validate.Execute(context.Background(), validateCommand())
	if err != nil || view.ID != "1000000000000000002" {
		t.Fatalf("replay failed: %+v %v", view, err)
	}
	for _, name := range []string{"pins", "artifacts", "insert", "complete", "active"} {
		if wasCalled(store, name) {
			t.Errorf("replay must not call %s", name)
		}
	}
	if *rig.supports != 0 {
		t.Fatal("a withdrawn catalog version must not block recovering a committed admission")
	}
}

func TestReplayConflictsAndIntegrity(t *testing.T) {
	fingerprint := normalization.ValidateFingerprint(vSession, "")
	for name, tc := range map[string]struct {
		claim persistence.ValidationClaim
		want  error
	}{
		"other payload":    {persistence.ValidationClaim{SessionID: vSession, Fingerprint: strings.Repeat("0", 64)}, importvalidate.ErrPayloadConflict},
		"no resource":      {persistence.ValidationClaim{Fingerprint: fingerprint}, importvalidate.ErrIntegrity},
		"other session":    {persistence.ValidationClaim{SessionID: vSession + 1, Fingerprint: fingerprint}, importvalidate.ErrIntegrity},
		"no resource+diff": {persistence.ValidationClaim{Fingerprint: strings.Repeat("0", 64)}, importvalidate.ErrIntegrity},
	} {
		store := newFakeStore()
		store.claim = tc.claim
		if _, err := newRig(t, store, true).validate.Execute(context.Background(), validateCommand()); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
		if wasCalled(store, "insert") {
			t.Errorf("%s created a Run", name)
		}
	}
}

func TestExplicitTargetMustEqualTheStoredPin(t *testing.T) {
	store := newFakeStore()
	cmd := validateCommand()
	cmd.Target = `{"v":"1"}`
	if _, err := newRig(t, store, true).validate.Execute(context.Background(), cmd); err != nil {
		t.Fatalf("an explicit target equal to the pin must be accepted: %v", err)
	}

	spaced := newFakeStore()
	cmd.Target = " {\"v\" : \"1\"}"
	if _, err := newRig(t, spaced, true).validate.Execute(context.Background(), cmd); !errors.Is(err, importvalidate.ErrInvalidArgument) {
		t.Fatalf("text that is not an object is a malformed request: %v", err)
	}
	cmd.Target = "{\"v\" : \"1\"}"
	if _, err := newRig(t, newFakeStore(), true).validate.Execute(context.Background(), cmd); err != nil {
		t.Fatalf("the same target with other whitespace is canonicalized before comparison: %v", err)
	}

	for name, change := range map[string]func(*fakeValidationStore, *importvalidate.Command){
		"different": func(_ *fakeValidationStore, c *importvalidate.Command) { c.Target = `{"v":"2"}` },
		"partial":   func(_ *fakeValidationStore, c *importvalidate.Command) { c.Target = `{}` },
		"no stored pin": func(s *fakeValidationStore, c *importvalidate.Command) {
			s.scope.VersionSetJSON = ""
			c.Target = `{"v":"1"}`
		},
		"in VALIDATING": func(s *fakeValidationStore, c *importvalidate.Command) {
			s.scope.Status = importing.Validating
			c.Target = `{"v":"2"}`
		},
		"after acceptance": func(s *fakeValidationStore, c *importvalidate.Command) {
			s.scope.Status = importing.Accepted
			c.Target = `{"v":"2"}`
		},
	} {
		store := newFakeStore()
		cmd := validateCommand()
		change(store, &cmd)
		if _, err := newRig(t, store, true).validate.Execute(context.Background(), cmd); !errors.Is(err, importvalidate.ErrVersionUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
		if wasCalled(store, "insert") || wasCalled(store, "complete") {
			t.Errorf("%s wrote state", name)
		}
	}
}

func TestOmittedAndExplicitTargetsUseDifferentFingerprints(t *testing.T) {
	omitted := normalization.ValidateFingerprint(vSession, "")
	explicit := normalization.ValidateFingerprint(vSession, `{"v":"1"}`)
	store := newFakeStore()
	store.claim = persistence.ValidationClaim{SessionID: vSession, Fingerprint: omitted}
	cmd := validateCommand()
	cmd.Target = `{"v":"1"}`
	if explicit == omitted {
		t.Fatal("fingerprints must differ")
	}
	if _, err := newRig(t, store, true).validate.Execute(context.Background(), cmd); !errors.Is(err, importvalidate.ErrPayloadConflict) {
		t.Fatalf("the same key with a different target spelling must conflict: %v", err)
	}
}

func TestStateBranches(t *testing.T) {
	store := newFakeStore()
	store.scope.Status = importing.Validating
	if view, err := newRig(t, store, true).validate.Execute(context.Background(), validateCommand()); err != nil || view.ID == "" {
		t.Fatalf("a new key joining the active Run must succeed: %v", err)
	}
	if !wasCalled(store, "complete") || wasCalled(store, "insert") || wasCalled(store, "pins") {
		t.Fatalf("joining records the key without a second Run: %v", store.calls)
	}

	store = newFakeStore()
	store.scope.Status = importing.Validating
	store.current = false
	if _, err := newRig(t, store, true).validate.Execute(context.Background(), validateCommand()); !errors.Is(err, importvalidate.ErrStateConflict) {
		t.Fatalf("an inactive Run must conflict: %v", err)
	}
	if wasCalled(store, "complete") {
		t.Fatal("a conflicting request must not leave a mapping")
	}

	for _, status := range []importing.Status{importing.Accepted, importing.Rejected, importing.ProcessingFailed} {
		store := newFakeStore()
		store.scope.Status = status
		if _, err := newRig(t, store, true).validate.Execute(context.Background(), validateCommand()); !errors.Is(err, importvalidate.ErrStateConflict) {
			t.Errorf("%s: %v", status, err)
		}
	}
}

func TestSessionAndBookMustAgree(t *testing.T) {
	for name, change := range map[string]func(*persistence.ValidationScope){
		"source timezone": func(s *persistence.ValidationScope) { s.SourceTimezone = "" },
		"review timezone": func(s *persistence.ValidationScope) { s.ReviewTimezone = "" },
		"position mode":   func(s *persistence.ValidationScope) { s.BookMode = "HEDGE" },
	} {
		store := newFakeStore()
		change(&store.scope)
		if _, err := newRig(t, store, true).validate.Execute(context.Background(), validateCommand()); !errors.Is(err, importvalidate.ErrRequestInvalid) {
			t.Errorf("%s: %v", name, err)
		}
		if wasCalled(store, "insert") {
			t.Errorf("%s created a Run", name)
		}
	}
}

func TestStoredPinMustBeSupportedExactly(t *testing.T) {
	store := newFakeStore()
	if _, err := newRig(t, store, false).validate.Execute(context.Background(), validateCommand()); !errors.Is(err, importvalidate.ErrVersionUnavailable) {
		t.Fatalf("an unsupported pin: %v", err)
	}
	if wasCalled(store, "artifacts") || wasCalled(store, "insert") {
		t.Fatal("nothing may be locked or written once the pin is unsupported")
	}

	store = newFakeStore()
	store.pins.VersionsJSON = `{"v":"other"}`
	if _, err := newRig(t, store, true).validate.Execute(context.Background(), validateCommand()); !errors.Is(err, importvalidate.ErrIntegrity) {
		t.Fatalf("pins read apart from the Session row: %v", err)
	}

	store = newFakeStore()
	store.fail["pins"] = importvalidate.ErrVersionUnavailable
	if _, err := newRig(t, store, true).validate.Execute(context.Background(), validateCommand()); !errors.Is(err, importvalidate.ErrVersionUnavailable) {
		t.Fatalf("a Session without a stored pin: %v", err)
	}
}

func TestArtifactChecks(t *testing.T) {
	mutate := func(index int, change func(*persistence.ValidationArtifact)) func(*fakeValidationStore) {
		return func(s *fakeValidationStore) { change(&s.rows[index]) }
	}
	for name, tc := range map[string]struct {
		change func(*fakeValidationStore)
		want   error
	}{
		"missing trade":       {func(s *fakeValidationStore) { s.rows = s.rows[:1] }, importvalidate.ErrMissingArtifact},
		"missing position":    {func(s *fakeValidationStore) { s.rows = s.rows[1:] }, importvalidate.ErrMissingArtifact},
		"duplicate role":      {func(s *fakeValidationStore) { s.rows = append(s.rows, s.rows[1]) }, importvalidate.ErrRoleConflict},
		"deleted slot":        {mutate(1, func(a *persistence.ValidationArtifact) { a.Retention = "DELETED" }), importvalidate.ErrArtifactDeleted},
		"expired at boundary": {mutate(1, func(a *persistence.ValidationArtifact) { a.RawExpiresAt = vNow }), importvalidate.ErrArtifactExpired},
		"expired after":       {mutate(0, func(a *persistence.ValidationArtifact) { a.RawExpiresAt = vNow.Add(-time.Second) }), importvalidate.ErrArtifactExpired},
		"wrong dialect":       {mutate(1, func(a *persistence.ValidationArtifact) { a.DialectCandidate = "BINANCE_USDS_POSITION_HISTORY_V1" }), importvalidate.ErrRequestInvalid},
		"stored hash":         {mutate(1, func(a *persistence.ValidationArtifact) { a.SHA256 = "abc" }), importvalidate.ErrIntegrity},
		"stored size":         {mutate(0, func(a *persistence.ValidationArtifact) { a.ByteSize = 0 }), importvalidate.ErrIntegrity},
		"stored content type": {mutate(0, func(a *persistence.ValidationArtifact) { a.ContentType = "application/zip" }), importvalidate.ErrIntegrity},
	} {
		store := newFakeStore()
		tc.change(store)
		if _, err := newRig(t, store, true).validate.Execute(context.Background(), validateCommand()); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
		if wasCalled(store, "insert") || wasCalled(store, "complete") {
			t.Errorf("%s left state behind", name)
		}
	}

	store := newFakeStore()
	store.rows[1].RawExpiresAt = vNow.Add(time.Nanosecond)
	if _, err := newRig(t, store, true).validate.Execute(context.Background(), validateCommand()); err != nil {
		t.Fatalf("raw bytes that expire one instant later are still usable: %v", err)
	}
}

func TestClockBeforeSessionUpdateIsNotStored(t *testing.T) {
	store := newFakeStore()
	store.scope.UpdatedAt = vNow.Add(time.Second)
	if _, err := newRig(t, store, true).validate.Execute(context.Background(), validateCommand()); !errors.Is(err, importvalidate.ErrUnavailable) {
		t.Fatalf("a clock behind the Session: %v", err)
	}
	if wasCalled(store, "insert") {
		t.Fatal("no Run may be stored with a creation time before the Session's last update")
	}
}

func TestStoreFailuresAreNotMasked(t *testing.T) {
	for _, step := range []string{"book", "scope", "claim", "pins", "artifacts", "insert", "complete", "view"} {
		for _, injected := range []error{importvalidate.ErrConcurrent, importvalidate.ErrNotFound, importvalidate.ErrDeleted, importvalidate.ErrIntegrity} {
			store := newFakeStore()
			store.fail[step] = injected
			if _, err := newRig(t, store, true).validate.Execute(context.Background(), validateCommand()); !errors.Is(err, injected) {
				t.Errorf("%s hid %v: %v", step, injected, err)
			}
		}
	}
}

func TestScopeMismatchIsIntegrity(t *testing.T) {
	for name, change := range map[string]func(*persistence.ValidationScope){
		"owner":   func(s *persistence.ValidationScope) { s.Owner = vOwner + 1 },
		"session": func(s *persistence.ValidationScope) { s.ID = vSession + 1 },
	} {
		store := newFakeStore()
		change(&store.scope)
		if _, err := newRig(t, store, true).validate.Execute(context.Background(), validateCommand()); !errors.Is(err, importvalidate.ErrIntegrity) {
			t.Errorf("%s: %v", name, err)
		}
		if wasCalled(store, "claim") {
			t.Errorf("%s reached the key claim", name)
		}
	}
}

func TestInvalidCommandIsRejectedBeforeAnyTransaction(t *testing.T) {
	for name, change := range map[string]func(*importvalidate.Command){
		"owner":         func(c *importvalidate.Command) { c.OwnerID = 0 },
		"revision":      func(c *importvalidate.Command) { c.MemberRevision = 0 },
		"session":       func(c *importvalidate.Command) { c.SessionID = -1 },
		"target syntax": func(c *importvalidate.Command) { c.Target = `{` },
		"target type":   func(c *importvalidate.Command) { c.Target = `[]` },
		"target float":  func(c *importvalidate.Command) { c.Target = `{"v":1.5}` },
	} {
		store := newFakeStore()
		cmd := validateCommand()
		change(&cmd)
		if _, err := newRig(t, store, true).validate.Execute(context.Background(), cmd); !errors.Is(err, importvalidate.ErrInvalidArgument) {
			t.Errorf("%s: %v", name, err)
		}
		if len(store.calls) != 0 {
			t.Errorf("%s opened a transaction", name)
		}
	}
	store := newFakeStore()
	cmd := validateCommand()
	cmd.Key = "bad key"
	if _, err := newRig(t, store, true).validate.Execute(context.Background(), cmd); !errors.Is(err, importvalidate.ErrInvalidKey) {
		t.Fatalf("invalid key: %v", err)
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := newRig(t, newFakeStore(), true).validate.Execute(cancelled, validateCommand()); !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled context: %v", err)
	}
}

func TestValidatorRequiresItsDependencies(t *testing.T) {
	retry := normalization.RetryPolicy{Version: "R", MaxAttempts: 1, MaxElapsed: time.Minute, InitialDelay: time.Second, MaxDelay: time.Second, Jitter: "NONE"}
	delivery := normalization.DeliveryPolicy{MaxAcceptedPayloadBytes: 1}
	run := func(context.Context, account.OwnerID, int64, func(context.Context, persistence.ImportValidationStore) error) error {
		return nil
	}
	supports := func(pinport.NativeOrigin, importing.Policy, string) bool { return true }
	now := func() time.Time { return vNow }
	ids := func() (ValidationIDs, error) { return ValidationIDs{}, nil }
	pin := normalization.ResultPinV1
	withPin := func(result normalization.ResultPin) func() (*Validator, error) {
		return func() (*Validator, error) { return NewValidator(run, supports, result, retry, delivery, now, ids) }
	}
	for name, build := range map[string]func() (*Validator, error){
		"run":      func() (*Validator, error) { return NewValidator(nil, supports, pin, retry, delivery, now, ids) },
		"supports": func() (*Validator, error) { return NewValidator(run, nil, pin, retry, delivery, now, ids) },
		"clock":    func() (*Validator, error) { return NewValidator(run, supports, pin, retry, delivery, nil, ids) },
		"ids":      func() (*Validator, error) { return NewValidator(run, supports, pin, retry, delivery, now, nil) },
		"retry": func() (*Validator, error) {
			return NewValidator(run, supports, pin, normalization.RetryPolicy{}, delivery, now, ids)
		},
		"delivery": func() (*Validator, error) {
			return NewValidator(run, supports, pin, retry, normalization.DeliveryPolicy{}, now, ids)
		},
		"no result pair": withPin(normalization.ResultPin{}),
		"crossed result pair": withPin(normalization.ResultPin{SchemaVersion: normalization.ResultPinV2.SchemaVersion,
			HashSpecificationVersion: normalization.ResultPinV1.HashSpecificationVersion}),
		"unknown result pair": withPin(normalization.ResultPin{SchemaVersion: "TRADING_NORMALIZATION_RESULT_V3",
			HashSpecificationVersion: "TRADING_NORMALIZATION_RESULT_HASH_V3"}),
	} {
		if _, err := build(); !errors.Is(err, importvalidate.ErrUnavailable) {
			t.Errorf("%s was accepted: %v", name, err)
		}
	}
	var missing *Validator
	if _, err := missing.Execute(context.Background(), validateCommand()); !errors.Is(err, importvalidate.ErrUnavailable) {
		t.Fatalf("a nil Validator: %v", err)
	}

	failing, _ := NewValidator(run, supports, pin, retry, delivery, now, func() (ValidationIDs, error) { return ValidationIDs{}, errors.New("entropy") })
	if _, err := failing.Execute(context.Background(), validateCommand()); !errors.Is(err, importvalidate.ErrUnavailable) {
		t.Fatalf("an ID source failure: %v", err)
	}
}
