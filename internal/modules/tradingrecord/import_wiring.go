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
}

type ImportCreationOptions struct {
	NextID         func(context.Context) (int64, error)
	Now            func() time.Time
	AuthorizeOwner func(context.Context, string) error
	ResolvePins    func(context.Context, *string) (ImportPinProfile, error)
}

// NewImportCreator installs no route/schema/default approval. Required capabilities are trusted dependencies.
func (m *Module) NewImportCreator(runner *database.Runner, options ImportCreationOptions) (func(context.Context, command.Command) (command.Result, error), error) {
	if m == nil || m.pool == nil || runner == nil || options.NextID == nil || options.Now == nil ||
		options.AuthorizeOwner == nil || options.ResolvePins == nil {
		return nil, command.ErrUnavailable
	}

	run := func(ctx context.Context, fn func(context.Context, persistence.ImportCreationStore) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, store.New(m.pool, scope))
		})
		return importCreationError(err)
	}
	selectPins := func(ctx context.Context, requested *string) (pinport.Selection, error) {
		profile, err := options.ResolvePins(ctx, requested)
		if err != nil {
			return pinport.Selection{}, importCreationError(err)
		}

		return importpins.Decode(importing.Policy{
			DataPolicyVersion:     profile.DataPolicyVersion,
			RetentionPolicy:       profile.RetentionPolicy,
			MaskingPolicyVersion:  profile.MaskingPolicyVersion,
			EvidenceRetention:     profile.EvidenceRetention,
			DeletionPolicyVersion: profile.DeletionPolicyVersion,
		}, profile.VersionSetJSON)
	}
	app, err := service.New(run, selectPins,
		func(ctx context.Context) (importing.ID, error) {
			id, err := options.NextID(ctx)
			return importing.ID(id), importCreationError(err)
		}, options.Now,
		func(ctx context.Context, owner account.OwnerID) error {
			return importCreationError(options.AuthorizeOwner(ctx, strconv.FormatInt(int64(owner), 10)))
		},
	)
	if err != nil {
		return nil, err
	}

	return app.Execute, nil
}

// Never expose driver/provider error text. Preserve safe uncertainty/cancellation classification.
func importCreationError(err error) error {
	if err == nil {
		return nil
	}

	if errors.Is(err, database.ErrCommitUnknown) {
		return command.ErrOutcomeUnknown
	}
	if errors.Is(err, database.ErrRollbackCleanup) {
		return command.ErrUnavailable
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
