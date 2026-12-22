// Package importing assembles Import creation, validation, upload and Session reads.
// It borrows the pool and Runner and mounts no route.
package importing

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/importpins"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/postgres"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
)

type CreationOptions struct {
	NextID             func(context.Context) (int64, error)
	ReplayProbeTimeout time.Duration
	Now                func() time.Time
	AuthorizeOwner     func(context.Context, string) error
	ResolvePins        func(context.Context, *string) (command.PinProfile, error)
}

// NewCreator connects admission dependencies without selecting or executing pins.
// It installs no route/schema/default approval.
func NewCreator(
	pool *pgxpool.Pool, runner *database.Runner, options CreationOptions,
) (func(context.Context, command.Command) (command.Result, error), error) {
	return newCreator(
		pool, runner, options.NextID, options.Now, options.AuthorizeOwner, options.ResolvePins, options.ReplayProbeTimeout, nil,
	)
}

func newCreator(
	pool *pgxpool.Pool,
	runner *database.Runner,
	nextID func(context.Context) (int64, error),
	now func() time.Time,
	authorizeOwner func(context.Context, string) error,
	resolvePins func(context.Context, *string) (command.PinProfile, error),
	probeTimeout time.Duration,
	lockMember func(context.Context, *database.Scope) error,
) (func(context.Context, command.Command) (command.Result, error), error) {
	if pool == nil || runner == nil || nextID == nil || now == nil ||
		(authorizeOwner == nil) == (lockMember == nil) || resolvePins == nil || probeTimeout <= 0 {
		return nil, command.ErrUnavailable
	}

	withTx := func(ctx context.Context, fn func(context.Context, port.ImportCreationStore) error) error {
		var operationStore *store.Store
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			if lockMember != nil {
				if err := lockMember(ctx, scope); err != nil {
					return err
				}
			}
			operationStore = store.New(pool, scope)
			return fn(ctx, operationStore)
		})
		if lockMember != nil && errors.Is(err, database.ErrCommitUnknown) && !operationStore.HasPendingAdmission() {
			return command.ErrUnavailable
		}
		return creationTxError(ctx, err)
	}
	selectPins := func(ctx context.Context, requested *string) (pinport.PreparedSelection, error) {
		profile, err := resolvePins(ctx, requested)
		if err != nil {
			return pinport.PreparedSelection{}, preparationError(err)
		}
		if err := ctx.Err(); err != nil {
			return pinport.PreparedSelection{}, err
		}
		if len(profile.VersionSetJSON) > pinport.MaxPinBytes || len(profile.ManifestJSON) > pinport.MaxManifestBytes ||
			len(profile.ApprovalEvidenceJSON) > pinport.MaxEvidenceBytes || len(profile.TermsSnapshotJSON) > pinport.MaxTermsBytes {
			return pinport.PreparedSelection{}, command.ErrIntegrity
		}
		decoded, err := importpins.Decode(domain.Policy{
			DataPolicyVersion:     profile.DataPolicyVersion,
			RetentionPolicy:       profile.RetentionPolicy,
			MaskingPolicyVersion:  profile.MaskingPolicyVersion,
			EvidenceRetention:     profile.EvidenceRetention,
			DeletionPolicyVersion: profile.DeletionPolicyVersion,
		}, profile.VersionSetJSON)
		if err != nil {
			return pinport.PreparedSelection{}, preparationError(err)
		}
		pins, err := pinport.NewPinnedValues(decoded)
		if err != nil {
			return pinport.PreparedSelection{}, preparationError(err)
		}
		archives, err := pinport.NewArchiveInputs([]byte(profile.ManifestJSON), []byte(profile.ApprovalEvidenceJSON), []byte(profile.TermsSnapshotJSON))
		if err != nil {
			return pinport.PreparedSelection{}, preparationError(err)
		}
		o := profile.Origin
		prepared, err := importpins.BindNative(pins, pinport.NativeOrigin{
			HashRule: o.HashRule, ManifestSHA256: o.ManifestSHA256, ProfileID: o.ProfileID,
			EvidenceSHA256: o.EvidenceSHA256, TermsID: o.TermsID, TermsSHA256: o.TermsSHA256,
		}, archives)
		return prepared, preparationError(err)
	}
	app, err := service.New(withTx, selectPins,
		func(ctx context.Context) (ident.SessionID, error) {
			id, err := nextID(ctx)
			if err != nil {
				return 0, identity.PreparationError(err, command.ErrUnavailable)
			}
			return ident.SessionID(id), nil
		}, now,
		func(ctx context.Context, owner ident.OwnerID) error {
			if authorizeOwner == nil {
				return nil
			}
			return preparationError(authorizeOwner(ctx, strconv.FormatInt(int64(owner), 10)))
		},
		probeTimeout,
	)
	if err != nil {
		return nil, err
	}

	return func(ctx context.Context, cmd command.Command) (command.Result, error) {
		result, err := app.Execute(ctx, cmd)
		if err != nil {
			return command.Result{}, creationError(err)
		}
		return result, nil
	}, nil
}

// Never expose driver/provider error text. Preserve safe uncertainty/cancellation classification.
func creationError(err error) error {
	if err == nil {
		return nil
	}

	if errors.Is(err, database.ErrCommitUnknown) || errors.Is(err, command.ErrOutcomeUnknown) {
		return command.ErrOutcomeUnknown
	}
	if errors.Is(err, database.ErrRollbackCleanup) {
		return command.ErrUnavailable
	}

	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	if errors.Is(err, pinport.ErrUnsupportedProfile) {
		return command.ErrVersionUnavailable
	}
	for _, invalid := range []error{pinport.ErrInvalidValues, pinport.ErrBinding, pinport.ErrIdentity, pinport.ErrBudget} {
		if errors.Is(err, invalid) {
			return command.ErrIntegrity
		}
	}

	for _, expected := range []error{
		command.ErrInvalidArgument, command.ErrInvalidSourceTimezone, command.ErrInvalidReviewTimezone,
		command.ErrVersionUnavailable, command.ErrNotFound, command.ErrDeleted, command.ErrConflict,
		command.ErrIntegrity, command.ErrUnavailable, command.ErrOutcomeUnknown,
		command.ErrAuthorityDenied, command.ErrAuthorityUnavailable,
		context.Canceled, context.DeadlineExceeded,
	} {
		if errors.Is(err, expected) {
			return expected
		}
	}

	return command.ErrUnavailable
}

// A failed ID/provider transaction is not the Import admission transaction.
func preparationError(err error) error {
	if errors.Is(err, database.ErrCommitUnknown) || errors.Is(err, database.ErrRollbackCleanup) ||
		errors.Is(err, command.ErrOutcomeUnknown) {
		return command.ErrUnavailable
	}
	return creationError(err)
}

// Preserve only the exact clean miss. Joined cleanup/transport/cancellation must
// reach the public-safe classification rather than preparation-error fallback.
func creationTxError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, database.ErrCommitUnknown) || errors.Is(err, database.ErrRollbackCleanup) ||
		errors.Is(err, command.ErrOutcomeUnknown) {
		return creationError(err)
	}
	if cause := ctx.Err(); cause != nil {
		return cause
	}
	if err == port.ErrNoCreationReceipt {
		return err
	}
	return creationError(err)
}
