package tradingrecord

import (
	"context"
	"errors"
	"strconv"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/importpins"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// ImportPinProfile is supplied by trusted composition, not an HTTP caller or user body.
// ResolvePins must approve registration, exact hashes/digests and support in one bounded snapshot.
type ImportPinProfile struct {
	DataPolicyVersion     string
	RetentionPolicy       string
	MaskingPolicyVersion  string
	EvidenceRetention     string
	DeletionPolicyVersion string
	VersionSetJSON        string
	Origin                ImportPinOrigin
	ManifestJSON          string
	ApprovalEvidenceJSON  string
	TermsSnapshotJSON     string
}

// ImportPinOrigin is composition input, not an HTTP DTO or approval assertion.
type ImportPinOrigin struct {
	HashRule       string
	ManifestSHA256 string
	ProfileID      string
	EvidenceSHA256 string
	TermsID        string
	TermsSHA256    string
}

type ImportCreationOptions struct {
	NextID             func(context.Context) (int64, error)
	ReplayProbeTimeout time.Duration
	Now                func() time.Time
	AuthorizeOwner     func(context.Context, string) error
	ResolvePins        func(context.Context, *string) (ImportPinProfile, error)
}

// NewImportCreator installs no route/schema/default approval. Required capabilities are trusted dependencies.
func (m *Module) NewImportCreator(runner *database.Runner, options ImportCreationOptions) (func(context.Context, command.Command) (command.Result, error), error) {
	if m == nil || m.pool == nil || runner == nil || options.NextID == nil || options.Now == nil ||
		options.AuthorizeOwner == nil || options.ResolvePins == nil || options.ReplayProbeTimeout <= 0 {
		return nil, command.ErrUnavailable
	}

	run := func(ctx context.Context, fn func(context.Context, persistence.ImportCreationStore) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, store.New(m.pool, scope))
		})
		return importCreationTxError(ctx, err)
	}
	selectPins := func(ctx context.Context, requested *string) (pinport.PreparedSelection, error) {
		profile, err := options.ResolvePins(ctx, requested)
		if err != nil {
			return pinport.PreparedSelection{}, importPreparationError(err)
		}
		if err := ctx.Err(); err != nil {
			return pinport.PreparedSelection{}, err
		}
		if len(profile.VersionSetJSON) > pinport.MaxPinBytes || len(profile.ManifestJSON) > pinport.MaxManifestBytes ||
			len(profile.ApprovalEvidenceJSON) > pinport.MaxEvidenceBytes || len(profile.TermsSnapshotJSON) > pinport.MaxTermsBytes {
			return pinport.PreparedSelection{}, command.ErrIntegrity
		}
		decoded, err := importpins.Decode(importing.Policy{
			DataPolicyVersion:     profile.DataPolicyVersion,
			RetentionPolicy:       profile.RetentionPolicy,
			MaskingPolicyVersion:  profile.MaskingPolicyVersion,
			EvidenceRetention:     profile.EvidenceRetention,
			DeletionPolicyVersion: profile.DeletionPolicyVersion,
		}, profile.VersionSetJSON)
		if err != nil {
			return pinport.PreparedSelection{}, importPreparationError(err)
		}
		pins, err := pinport.NewPinnedValues(decoded)
		if err != nil {
			return pinport.PreparedSelection{}, importPreparationError(err)
		}
		archives, err := pinport.NewArchiveInputs([]byte(profile.ManifestJSON), []byte(profile.ApprovalEvidenceJSON), []byte(profile.TermsSnapshotJSON))
		if err != nil {
			return pinport.PreparedSelection{}, importPreparationError(err)
		}
		o := profile.Origin
		prepared, err := importpins.BindNative(pins, pinport.NativeOrigin{
			HashRule: o.HashRule, ManifestSHA256: o.ManifestSHA256, ProfileID: o.ProfileID,
			EvidenceSHA256: o.EvidenceSHA256, TermsID: o.TermsID, TermsSHA256: o.TermsSHA256,
		}, archives)
		return prepared, importPreparationError(err)
	}
	app, err := service.New(run, selectPins,
		func(ctx context.Context) (importing.ID, error) {
			id, err := options.NextID(ctx)
			return importing.ID(id), importPreparationError(err)
		}, options.Now,
		func(ctx context.Context, owner account.OwnerID) error {
			return importPreparationError(options.AuthorizeOwner(ctx, strconv.FormatInt(int64(owner), 10)))
		},
		options.ReplayProbeTimeout,
	)
	if err != nil {
		return nil, err
	}

	return func(ctx context.Context, cmd command.Command) (command.Result, error) {
		result, err := app.Execute(ctx, cmd)
		if err != nil {
			return command.Result{}, importCreationError(err)
		}
		return result, nil
	}, nil
}

// Never expose driver/provider error text. Preserve safe uncertainty/cancellation classification.
func importCreationError(err error) error {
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
		context.Canceled, context.DeadlineExceeded,
	} {
		if errors.Is(err, expected) {
			return expected
		}
	}

	return command.ErrUnavailable
}

// A failed ID/provider transaction is not the Import admission transaction.
func importPreparationError(err error) error {
	if errors.Is(err, database.ErrCommitUnknown) || errors.Is(err, database.ErrRollbackCleanup) ||
		errors.Is(err, command.ErrOutcomeUnknown) {
		return command.ErrUnavailable
	}
	return importCreationError(err)
}

// Preserve only the exact clean miss. Joined cleanup/transport/cancellation must
// reach the public-safe classification rather than preparation-error fallback.
func importCreationTxError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, database.ErrCommitUnknown) || errors.Is(err, database.ErrRollbackCleanup) ||
		errors.Is(err, command.ErrOutcomeUnknown) {
		return importCreationError(err)
	}
	if cause := ctx.Err(); cause != nil {
		return cause
	}
	if err == persistence.ErrNoCreationReceipt {
		return err
	}
	return importCreationError(err)
}
