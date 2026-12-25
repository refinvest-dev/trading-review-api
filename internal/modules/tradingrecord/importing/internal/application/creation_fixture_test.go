package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

const (
	newSession    = 31
	storedSession = 21
	// These are the steps before Execute knows whether the key is new.
	preflightMiss = "authorize begin lookup parent commit"
)

var (
	errStep = errors.New("synthetic step failure")
	// PostgreSQL keeps microseconds; the clock is finer.
	createdAt = time.Date(2026, 12, 17, 3, 4, 5, 678901234, time.UTC)
)

// creationRig runs Execute with fakes that write every step into one log. It also is the creation Store.
type creationRig struct {
	service *Service
	log     []string
	// fail holds errors by step. "parent#2" fails only the second parent load.
	fail map[string]error
	// before runs ahead of a step and uses the same names as fail.
	before map[string]func()
	counts map[string]int

	lookup, fence port.ImportCreationClaim
	parent        domain.BookParent
	receipt       port.ImportCreationReceipt
	prepared      pinport.PreparedSelection
	id            ident.SessionID
	at            time.Time
	noStore       int

	changeInserted func(*port.ImportCreationReceipt)

	askedPolicy *string
	inserted    domain.CreationSnapshot
	completed   string
	probe       context.Context
}

func newCreationRig(t *testing.T) *creationRig {
	t.Helper()
	r := &creationRig{
		fail:     map[string]error{},
		before:   map[string]func(){},
		counts:   map[string]int{},
		lookup:   port.ImportCreationClaim{New: true},
		fence:    port.ImportCreationClaim{New: true},
		parent:   domain.BookParent{ID: 2, Owner: 1, PositionMode: "ONE_WAY", Status: lifecycle.Active},
		prepared: preparedPins(t),
		id:       newSession,
		at:       createdAt,
	}
	r.receipt = storedReceipt(r.prepared)

	service, err := New(
		r.withTx,
		func(_ context.Context, policy *string) (pinport.PreparedSelection, error) {
			if policy != nil {
				asked := *policy
				r.askedPolicy = &asked
				*policy = "changed by the pin provider"
			}
			return r.prepared, r.step("pins")
		},
		func(context.Context) (ident.SessionID, error) { return r.id, r.step("id") },
		func() time.Time {
			_ = r.step("clock")
			return r.at
		},
		func(_ context.Context, owner ident.OwnerID) error {
			if owner != 1 {
				t.Errorf("authorized owner %d", owner)
			}
			return r.step("authorize")
		},
		time.Minute,
	)
	if err != nil {
		t.Fatal(err)
	}
	r.service = service

	return r
}

func (r *creationRig) step(name string) error {
	r.log = append(r.log, name)
	r.counts[name]++
	numbered := fmt.Sprintf("%s#%d", name, r.counts[name])
	for _, key := range []string{name, numbered} {
		if run := r.before[key]; run != nil {
			run()
		}
	}
	if err := r.fail[numbered]; err != nil {
		return err
	}

	return r.fail[name]
}

// withTx returns the callback error unchanged, as the Runner does after a clean rollback.
func (r *creationRig) withTx(ctx context.Context, fn func(context.Context, port.ImportCreationStore) error) error {
	r.probe = ctx
	if err := r.step("begin"); err != nil {
		return err
	}

	var store port.ImportCreationStore = r
	if r.counts["begin"] == r.noStore {
		store = nil
	}
	if err := fn(ctx, store); err != nil {
		if cleanup := r.step("rollback"); cleanup != nil {
			return errors.Join(err, cleanup)
		}
		return err
	}

	return r.step("commit")
}

func (r *creationRig) Lookup(_ context.Context, owner ident.OwnerID, key string) (port.ImportCreationClaim, error) {
	return r.lookup, errors.Join(r.step("lookup"), wantKey(owner, key))
}

func (r *creationRig) AcquireFence(_ context.Context, owner ident.OwnerID, key string) (port.ImportCreationClaim, error) {
	return r.fence, errors.Join(r.step("fence"), wantKey(owner, key))
}

func (r *creationRig) LoadParentByBookID(_ context.Context, owner ident.OwnerID, id ident.BookID) (domain.BookParent, error) {
	err := r.step("parent")
	if owner != 1 || id != 2 {
		err = errors.Join(err, fmt.Errorf("loaded parent %d of owner %d", id, owner))
	}

	return r.parent, err
}

func (r *creationRig) LoadCreationReceiptByID(
	_ context.Context,
	owner ident.OwnerID,
	id ident.SessionID,
) (port.ImportCreationReceipt, error) {
	err := r.step("receipt")
	if owner != 1 || id != storedSession {
		err = errors.Join(err, fmt.Errorf("loaded receipt %d of owner %d", id, owner))
	}

	return r.receipt, err
}

func (r *creationRig) Insert(
	_ context.Context,
	session *domain.Session,
	prepared pinport.PreparedSelection,
) (port.ImportCreationReceipt, error) {
	if err := r.step("insert"); err != nil {
		return port.ImportCreationReceipt{}, err
	}

	created, err := session.Snapshot()
	if err != nil {
		return port.ImportCreationReceipt{}, err
	}
	r.inserted = created

	receipt := port.ImportCreationReceipt{
		ID:                   created.ID,
		BookID:               created.BookID,
		Owner:                created.Owner,
		SourceTimezone:       created.SourceTimezone,
		ReviewTimezone:       created.ReviewTimezone,
		DeclaredPositionMode: created.DeclaredPositionMode,
		Pins:                 prepared.Pins(),
		Origin:               prepared.Origin(),
		Status:               string(created.Status),
		CreatedAt:            created.CreatedAt.Truncate(time.Microsecond),
		UpdatedAt:            created.UpdatedAt.Truncate(time.Microsecond),
	}
	if r.changeInserted != nil {
		r.changeInserted(&receipt)
	}

	return receipt, nil
}

func (r *creationRig) Complete(
	_ context.Context,
	owner ident.OwnerID,
	key string,
	id ident.SessionID,
	requestFingerprint string,
) error {
	r.completed = fmt.Sprintf("%d %s", id, requestFingerprint)
	return errors.Join(r.step("complete"), wantKey(owner, key))
}

func wantKey(owner ident.OwnerID, key string) error {
	if owner != 1 || key != "key" {
		return fmt.Errorf("used key %q of owner %d", key, owner)
	}

	return nil
}

// want runs Execute, checks the result, the error and every step that ran, and returns the error.
func (r *creationRig) want(t *testing.T, cmd command.Command, sessionID string, wantErr error, steps ...string) error {
	t.Helper()
	return r.wantContext(t, context.Background(), cmd, sessionID, wantErr, steps...)
}

func (r *creationRig) wantContext(
	t *testing.T,
	ctx context.Context,
	cmd command.Command,
	sessionID string,
	wantErr error,
	steps ...string,
) error {
	t.Helper()
	got, err := r.service.Execute(ctx, cmd)
	if got.SessionID != sessionID || !errors.Is(err, wantErr) {
		t.Fatalf("got %q, %v; want %q, %v", got.SessionID, err, sessionID, wantErr)
	}
	if log := strings.Join(r.log, " "); log != strings.Join(steps, " ") {
		t.Fatalf("steps:\n got %s\nwant %s", log, strings.Join(steps, " "))
	}

	return err
}

// replayOf makes the stored Session the owner of the key for the given command.
func (r *creationRig) replayOf(cmd command.Command) port.ImportCreationClaim {
	policy := r.receipt.Pins.Policy().DataPolicyVersion
	if cmd.DataPolicyVersion != nil {
		policy = *cmd.DataPolicyVersion
	}

	return port.ImportCreationClaim{SessionID: storedSession, Fingerprint: fingerprint(cmd, policy)}
}

func storedReceipt(prepared pinport.PreparedSelection) port.ImportCreationReceipt {
	cmd := request()

	return port.ImportCreationReceipt{
		ID:                   storedSession,
		BookID:               2,
		Owner:                1,
		SourceTimezone:       cmd.SourceTimezone,
		ReviewTimezone:       cmd.ReviewTimezone,
		DeclaredPositionMode: cmd.DeclaredPositionMode,
		Pins:                 prepared.Pins(),
		Origin:               prepared.Origin(),
		Status:               string(domain.Received),
		CreatedAt:            vNow,
		UpdatedAt:            vNow,
	}
}

// pinnedValues are structurally valid. They are not an approved Native profile.
func pinnedValues(t *testing.T, changes ...func(*pinport.Selection)) pinport.PinnedValues {
	t.Helper()
	selection := pinport.Selection{
		Policy: domain.Policy{
			DataPolicyVersion:     "POLICY_V1",
			RetentionPolicy:       "RETENTION_V1",
			MaskingPolicyVersion:  "MASK_V1",
			EvidenceRetention:     "BOOK_LIFECYCLE",
			DeletionPolicyVersion: "DELETE_V1",
		},
		Versions:     vVersions(),
		VersionsJSON: `{"structural":true}`,
	}
	for _, change := range changes {
		change(&selection)
	}

	values, err := pinport.NewPinnedValues(selection)
	if err != nil {
		t.Fatal(err)
	}

	return values
}

func preparedPins(t *testing.T) pinport.PreparedSelection {
	t.Helper()
	archives, err := pinport.NewArchiveInputs([]byte("manifest"), []byte("evidence"), []byte("terms"))
	if err != nil {
		t.Fatal(err)
	}

	prepared, err := pinport.NewPreparedSelection(pinnedValues(t), pinport.NativeOrigin{
		HashRule:       pinport.NativeHashRule,
		ProfileID:      "profile-1",
		TermsID:        "terms-1",
		ManifestSHA256: archives.Manifest.SHA256(),
		EvidenceSHA256: archives.Evidence.SHA256(),
		TermsSHA256:    archives.Terms.SHA256(),
	}, archives)
	if err != nil {
		t.Fatal(err)
	}

	return prepared
}

func text(value string) *string { return &value }
