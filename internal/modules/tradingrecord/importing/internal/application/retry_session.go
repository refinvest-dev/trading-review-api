package application

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importretry"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/rawartifact"
)

// RunImportRetry runs fn in one transaction that already holds the transition gate and the Member lock
// for the given revision.
type RunImportRetry func(context.Context, ident.OwnerID, int64, func(context.Context, port.ImportRetryStore) error) error

// Retrier admits the explicit retry of a failed Session (ADR-110). The new Run keeps the input and the result pair of
// the failed one, so there is no result pair to configure; only the two policies are current.
type Retrier struct {
	run      RunImportRetry
	supports SupportsPin
	retry    normalizationrun.RetryPolicy
	delivery normalizationrun.DeliveryPolicy
	now      func() time.Time
	newIDs   func() (ValidationIDs, error)
}

func NewRetrier(
	run RunImportRetry, supports SupportsPin, retry normalizationrun.RetryPolicy, delivery normalizationrun.DeliveryPolicy,
	now func() time.Time, newIDs func() (ValidationIDs, error),
) (*Retrier, error) {
	if run == nil || supports == nil || now == nil || newIDs == nil || retry.Validate() != nil || delivery.Validate() != nil {
		return nil, importretry.ErrUnavailable
	}
	return &Retrier{run: run, supports: supports, retry: retry, delivery: delivery, now: now, newIDs: newIDs}, nil
}

func (r *Retrier) Execute(ctx context.Context, cmd importretry.Command) (importsession.SessionView, error) {
	if r == nil || r.run == nil {
		return importsession.SessionView{}, importretry.ErrUnavailable
	}
	if cmd.OwnerID <= 0 || cmd.MemberRevision <= 0 || cmd.SessionID <= 0 {
		return importsession.SessionView{}, importretry.ErrInvalidArgument
	}
	if !idempotency.ValidKey(cmd.Key) {
		return importsession.SessionView{}, importretry.ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return importsession.SessionView{}, err
	}

	ids, err := r.newIDs()
	if err != nil {
		return importsession.SessionView{}, importretry.ErrUnavailable
	}

	var view importsession.SessionView
	err = r.run(ctx, ident.OwnerID(cmd.OwnerID), cmd.MemberRevision, func(ctx context.Context, store port.ImportRetryStore) error {
		var err error
		view, err = r.admit(ctx, store, cmd, ids)
		return err
	})
	if err != nil {
		return importsession.SessionView{}, err
	}
	return view, nil
}

func (r *Retrier) admit(
	ctx context.Context, store port.ImportRetryStore, cmd importretry.Command, ids ValidationIDs,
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
		return importsession.SessionView{}, importretry.ErrIntegrity
	}

	fingerprint := normalizationrun.RetryFingerprint(cmd.SessionID)
	claim, err := store.ClaimValidationKey(ctx, owner, cmd.Key, fingerprint)
	if err != nil {
		return importsession.SessionView{}, err
	}
	if !claim.New {
		return replayAdmission(ctx, store, scope, claim, fingerprint, r.now().UTC())
	}

	switch scope.Status {
	case domain.ProcessingFailed:
	case domain.Validating:
		return joinActiveRun(ctx, store, scope, cmd.Key, r.now().UTC())
	default:
		return importsession.SessionView{}, importretry.ErrStateConflict
	}
	return r.admitFailed(ctx, store, scope, cmd.Key, ids)
}

// admitFailed judges a new key on a failed Session. The raw files come before the stored failure: a Session that
// failed because they expired is not retryable, and its owner must hear to upload again.
func (r *Retrier) admitFailed(
	ctx context.Context, store port.ImportRetryStore, scope port.ValidationScope, key string, ids ValidationIDs,
) (importsession.SessionView, error) {
	artifacts, err := store.LockValidationArtifacts(ctx, scope)
	if err != nil {
		return importsession.SessionView{}, err
	}
	// One clock reading after every lock decides expiry and the Run's creation time.
	now := r.now().UTC()
	if now.Before(scope.UpdatedAt) {
		return importsession.SessionView{}, importretry.ErrUnavailable
	}
	trade, position, err := retainedArtifacts(artifacts, now)
	if err != nil {
		return importsession.SessionView{}, err
	}

	retryable, err := store.FailureRetryable(ctx, scope)
	if err != nil {
		return importsession.SessionView{}, err
	}
	if !retryable {
		return importsession.SessionView{}, importretry.ErrStateConflict
	}

	// The first Run was admitted, so its Session and Book declared the same input.
	if scope.SourceTimezone == "" || scope.ReviewTimezone == "" || scope.DeclaredPositionMode != scope.BookMode {
		return importsession.SessionView{}, importretry.ErrIntegrity
	}

	pins, err := store.LoadValidationPins(ctx, scope)
	if err != nil {
		return importsession.SessionView{}, err
	}
	if pins.VersionsJSON != scope.VersionSetJSON {
		return importsession.SessionView{}, importretry.ErrIntegrity
	}
	if !r.supports(pins.Origin, pins.Policy, pins.VersionsJSON) {
		return importsession.SessionView{}, importretry.ErrVersionUnavailable
	}

	previous, err := store.LoadFailedRun(ctx, scope)
	if err != nil {
		return importsession.SessionView{}, err
	}
	admission, err := normalizationrun.NewRetryAdmission(normalizationrun.AdmissionInput{
		Owner: int64(scope.Owner), BookID: int64(scope.BookID), SessionID: int64(scope.ID),
		Venue: scope.Venue, ProductFamily: scope.ProductFamily, SettlementAsset: scope.SettlementAsset, PositionMode: scope.BookMode,
		SourceTimezone: scope.SourceTimezone, ReviewTimezone: scope.ReviewTimezone,
		Trade: trade, Position: position,
		Versions: pins.Versions, VersionSetJSON: pins.VersionsJSON, InstrumentTermsJSON: pins.InstrumentsJSON,
		DataPolicyVersion: pins.Policy.DataPolicyVersion,
		Generation:        scope.Generation, Retry: r.retry, Delivery: r.delivery,
		RunID: ids.RunID, DispatchID: ids.DispatchID, AttemptToken: ids.AttemptToken, Now: now,
	}, previous)
	switch {
	case errors.Is(err, normalizationrun.ErrInputChanged):
		return importsession.SessionView{}, importretry.ErrIdentityConflict
	case errors.Is(err, normalizationrun.ErrUnsupported):
		return importsession.SessionView{}, importretry.ErrVersionUnavailable
	case err != nil:
		return importsession.SessionView{}, importretry.ErrIntegrity
	}

	if err := store.InsertAdmission(ctx, scope, admission); err != nil {
		return importsession.SessionView{}, err
	}
	return completeAdmission(ctx, store, scope, key, now)
}

// retainedArtifacts returns both raw descriptors while the files can still be read. Expiry is judged first for both
// roles, because the cleanup of an expired file also ends its retention and the answer must not change with it.
// The Session was validated once, so a missing, doubled or malformed descriptor is a restore fault.
func retainedArtifacts(rows []port.ValidationArtifact, now time.Time) (trade, position normalizationrun.ArtifactInput, err error) {
	roles := make(map[string]int, 2)
	expired, removed := false, false
	for _, row := range rows {
		roles[row.Role]++
		expired = expired || !now.Before(row.RawExpiresAt)
		removed = removed || row.Retention != "ACTIVE"
	}

	switch {
	case len(rows) != 2 || roles[rawartifact.TradeHistoryRole] != 1 || roles[rawartifact.PositionHistoryRole] != 1:
		return trade, position, importretry.ErrIntegrity
	case expired:
		return trade, position, importretry.ErrArtifactExpired
	case removed:
		return trade, position, importretry.ErrArtifactDeleted
	}

	trade, position, err = requiredArtifacts(rows, now)
	if err != nil {
		return normalizationrun.ArtifactInput{}, normalizationrun.ArtifactInput{}, importretry.ErrIntegrity
	}
	return trade, position, nil
}
