package application

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/rawartifact"
)

// RunImportValidation runs fn in one transaction that already holds the transition gate and the Member lock
// for the given revision.
type RunImportValidation func(context.Context, ident.OwnerID, int64, func(context.Context, port.ImportValidationStore) error) error

// SupportsPin reports whether the approved catalog holds exactly this stored pin. It is never answered from
// the current configuration, and a pin that is current today is not thereby executable.
type SupportsPin func(pinport.NativeOrigin, domain.Policy, string) bool

// ValidationIDs are the identifiers of a new Run; they are discarded when the request ends as a replay.
type ValidationIDs struct{ RunID, DispatchID, AttemptToken string }

type Validator struct {
	run      RunImportValidation
	supports SupportsPin
	// result is the pair every new Run is admitted with. A stored Run keeps its own.
	result   normalizationrun.ResultPin
	retry    normalizationrun.RetryPolicy
	delivery normalizationrun.DeliveryPolicy
	now      func() time.Time
	newIDs   func() (ValidationIDs, error)
}

func NewValidator(
	run RunImportValidation, supports SupportsPin, result normalizationrun.ResultPin, retry normalizationrun.RetryPolicy,
	delivery normalizationrun.DeliveryPolicy, now func() time.Time, newIDs func() (ValidationIDs, error),
) (*Validator, error) {
	if run == nil || supports == nil || !result.Supported() || now == nil || newIDs == nil || retry.Validate() != nil ||
		delivery.Validate() != nil {
		return nil, importvalidate.ErrUnavailable
	}
	return &Validator{run: run, supports: supports, result: result, retry: retry, delivery: delivery, now: now,
		newIDs: newIDs}, nil
}

func (v *Validator) Execute(ctx context.Context, cmd importvalidate.Command) (importsession.SessionView, error) {
	if v == nil || v.run == nil {
		return importsession.SessionView{}, importvalidate.ErrUnavailable
	}
	if cmd.OwnerID <= 0 || cmd.MemberRevision <= 0 || cmd.SessionID <= 0 {
		return importsession.SessionView{}, importvalidate.ErrInvalidArgument
	}
	if !idempotency.ValidKey(cmd.Key) {
		return importsession.SessionView{}, importvalidate.ErrInvalidKey
	}
	target, err := canonicalTarget(cmd.Target)
	if err != nil {
		return importsession.SessionView{}, err
	}
	if err := ctx.Err(); err != nil {
		return importsession.SessionView{}, err
	}

	ids, err := v.newIDs()
	if err != nil {
		return importsession.SessionView{}, importvalidate.ErrUnavailable
	}
	cmd.Target = target
	fingerprint := normalizationrun.ValidateFingerprint(cmd.SessionID, target)

	var view importsession.SessionView
	err = v.run(ctx, ident.OwnerID(cmd.OwnerID), cmd.MemberRevision, func(ctx context.Context, store port.ImportValidationStore) error {
		var err error
		view, err = v.admit(ctx, store, cmd, fingerprint, ids)
		return err
	})
	if err != nil {
		return importsession.SessionView{}, err
	}
	return view, nil
}

// canonicalTarget accepts only a JSON object of strings, nested objects, arrays and integers, the shape of a
// version set. Anything else cannot equal a stored pin and is a malformed request, not a version mismatch.
func canonicalTarget(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if raw[0] != '{' {
		return "", importvalidate.ErrInvalidArgument
	}
	canonical, err := normalizationrun.CanonicalText(raw)
	if err != nil {
		return "", importvalidate.ErrInvalidArgument
	}
	return canonical, nil
}

func (v *Validator) admit(
	ctx context.Context, store port.ImportValidationStore, cmd importvalidate.Command, fingerprint string, ids ValidationIDs,
) (importsession.SessionView, error) {
	owner, sessionID := ident.OwnerID(cmd.OwnerID), ident.SessionID(cmd.SessionID)

	parent, err := store.ValidationBook(ctx, owner, sessionID)
	if err != nil {
		return importsession.SessionView{}, err
	}
	scope, err := store.LockValidationScope(ctx, owner, parent, sessionID)
	if err != nil {
		return importsession.SessionView{}, err
	}
	if scope.Owner != owner || scope.ID != sessionID || scope.BookID != parent {
		return importsession.SessionView{}, importvalidate.ErrIntegrity
	}

	claim, err := store.ClaimValidationKey(ctx, owner, cmd.Key, fingerprint)
	if err != nil {
		return importsession.SessionView{}, err
	}
	if !claim.New {
		return replayAdmission(ctx, store, scope, claim, fingerprint, v.now().UTC())
	}

	if err := checkTarget(cmd.Target, scope); err != nil {
		return importsession.SessionView{}, err
	}
	switch scope.Status {
	case domain.Received:
	case domain.Validating:
		return joinActiveRun(ctx, store, scope, cmd.Key, v.now().UTC())
	default:
		return importsession.SessionView{}, importvalidate.ErrStateConflict
	}
	if scope.SourceTimezone == "" || scope.ReviewTimezone == "" || scope.BookMode != scope.DeclaredPositionMode {
		return importsession.SessionView{}, importvalidate.ErrRequestInvalid
	}

	pins, err := store.LoadValidationPins(ctx, scope)
	if err != nil {
		return importsession.SessionView{}, err
	}
	if pins.VersionsJSON != scope.VersionSetJSON {
		return importsession.SessionView{}, importvalidate.ErrIntegrity
	}
	if !v.supports(pins.Origin, pins.Policy, pins.VersionsJSON) {
		return importsession.SessionView{}, importvalidate.ErrVersionUnavailable
	}

	artifacts, err := store.LockValidationArtifacts(ctx, scope)
	if err != nil {
		return importsession.SessionView{}, err
	}
	// One clock reading after every lock decides expiry and the Run's creation time.
	now := v.now().UTC()
	if now.Before(scope.UpdatedAt) {
		return importsession.SessionView{}, importvalidate.ErrUnavailable
	}
	trade, position, err := requiredArtifacts(artifacts, now)
	if err != nil {
		return importsession.SessionView{}, err
	}

	admission, err := normalizationrun.NewAdmission(normalizationrun.AdmissionInput{
		Owner: cmd.OwnerID, BookID: int64(scope.BookID), SessionID: int64(scope.ID),
		Venue: scope.Venue, ProductFamily: scope.ProductFamily, SettlementAsset: scope.SettlementAsset, PositionMode: scope.BookMode,
		SourceTimezone: scope.SourceTimezone, ReviewTimezone: scope.ReviewTimezone,
		Trade: trade, Position: position,
		Versions: pins.Versions, VersionSetJSON: pins.VersionsJSON, InstrumentTermsJSON: pins.InstrumentsJSON,
		DataPolicyVersion: pins.Policy.DataPolicyVersion, ResultPin: v.result,
		Generation: scope.Generation, Retry: v.retry, Delivery: v.delivery,
		RunID: ids.RunID, DispatchID: ids.DispatchID, AttemptToken: ids.AttemptToken, Now: now,
	})
	switch {
	case errors.Is(err, normalizationrun.ErrUnsupported):
		return importsession.SessionView{}, importvalidate.ErrVersionUnavailable
	case err != nil:
		return importsession.SessionView{}, importvalidate.ErrIntegrity
	}

	if err := store.InsertAdmission(ctx, scope, admission); err != nil {
		return importsession.SessionView{}, err
	}
	return completeAdmission(ctx, store, scope, cmd.Key, now)
}

// replayAdmission returns the original admission's current Session. The pin, the catalog and raw expiry are not checked
// again, so a version withdrawn later does not block recovering an admission that already committed.
func replayAdmission(
	ctx context.Context, store port.ImportValidationStore, scope port.ValidationScope,
	claim port.ValidationClaim, fingerprint string, now time.Time,
) (importsession.SessionView, error) {
	if claim.SessionID <= 0 {
		return importsession.SessionView{}, importvalidate.ErrIntegrity
	}
	if claim.Fingerprint != fingerprint {
		return importsession.SessionView{}, importvalidate.ErrPayloadConflict
	}
	if claim.SessionID != scope.ID {
		return importsession.SessionView{}, importvalidate.ErrIntegrity
	}
	return store.ValidationView(ctx, scope, now)
}

// joinActiveRun records a new key for a Session whose Run is already active, without a second Run.
func joinActiveRun(
	ctx context.Context, store port.ImportValidationStore, scope port.ValidationScope, key string, now time.Time,
) (importsession.SessionView, error) {
	current, err := store.ActiveRunIsCurrent(ctx, scope)
	if err != nil {
		return importsession.SessionView{}, err
	}
	if !current {
		return importsession.SessionView{}, importvalidate.ErrStateConflict
	}
	return completeAdmission(ctx, store, scope, key, now)
}

func completeAdmission(
	ctx context.Context, store port.ImportValidationStore, scope port.ValidationScope, key string, now time.Time,
) (importsession.SessionView, error) {
	if err := store.CompleteValidationKey(ctx, scope.Owner, key, scope.ID); err != nil {
		return importsession.SessionView{}, err
	}
	return store.ValidationView(ctx, scope, now)
}

// checkTarget confirms an explicit target is exactly the Session's stored pin. A Session without a pin
// cannot be validated and is never filled from the current configuration.
func checkTarget(target string, scope port.ValidationScope) error {
	if target == "" {
		return nil
	}
	if scope.VersionSetJSON == "" {
		return importvalidate.ErrVersionUnavailable
	}
	pinned, err := normalizationrun.CanonicalText(scope.VersionSetJSON)
	if err != nil || pinned != target {
		return importvalidate.ErrVersionUnavailable
	}
	return nil
}

func requiredArtifacts(rows []port.ValidationArtifact, now time.Time) (normalizationrun.ArtifactInput, normalizationrun.ArtifactInput, error) {
	trade, err := requiredArtifact(rows, rawartifact.TradeHistoryRole, now)
	if err != nil {
		return normalizationrun.ArtifactInput{}, normalizationrun.ArtifactInput{}, err
	}
	position, err := requiredArtifact(rows, rawartifact.PositionHistoryRole, now)
	if err != nil {
		return normalizationrun.ArtifactInput{}, normalizationrun.ArtifactInput{}, err
	}
	return trade, position, nil
}

func requiredArtifact(rows []port.ValidationArtifact, role string, now time.Time) (normalizationrun.ArtifactInput, error) {
	var matches []port.ValidationArtifact
	for _, row := range rows {
		if row.Role == role {
			matches = append(matches, row)
		}
	}
	switch {
	case len(matches) == 0:
		return normalizationrun.ArtifactInput{}, importvalidate.ErrMissingArtifact
	case len(matches) > 1:
		return normalizationrun.ArtifactInput{}, importvalidate.ErrRoleConflict
	}

	artifact := matches[0]
	if artifact.Retention != "ACTIVE" {
		return normalizationrun.ArtifactInput{}, importvalidate.ErrArtifactDeleted
	}
	if !now.Before(artifact.RawExpiresAt) {
		return normalizationrun.ArtifactInput{}, importvalidate.ErrArtifactExpired
	}

	content := rawartifact.Content{
		Role: artifact.Role, ContentType: artifact.ContentType, ByteSize: artifact.ByteSize,
		SHA256: artifact.SHA256, DialectCandidate: artifact.DialectCandidate,
	}
	if artifact.DialectCandidate != "AUTO" && artifact.DialectCandidate != roleDialect(role) {
		return normalizationrun.ArtifactInput{}, importvalidate.ErrRequestInvalid
	}
	// A stored size, hash or descriptor outside the upload contract is a restore fault, not an expired source.
	if artifact.ID <= 0 || !content.Valid() {
		return normalizationrun.ArtifactInput{}, importvalidate.ErrIntegrity
	}
	return normalizationrun.ArtifactInput{
		ID: artifact.ID, Role: role, SHA256: artifact.SHA256, ContentLength: artifact.ByteSize,
		MediaType: artifact.ContentType, Dialect: artifact.DialectCandidate,
	}, nil
}

func roleDialect(role string) string {
	if role == rawartifact.TradeHistoryRole {
		return "BINANCE_USDS_TRADE_HISTORY_V1"
	}
	return "BINANCE_USDS_POSITION_HISTORY_V1"
}
