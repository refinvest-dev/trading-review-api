package importing

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/postgres"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
)

// RunOptions are the startup-validated, immutable inputs of both admissions of a Run. Supports answers from the
// approved catalog loaded at startup whether it holds exactly the stored pin (policy, origin and version document;
// the archive bodies are not part of the question). It never reads the current configuration.
type RunOptions struct {
	Supports                func(command.PinProfile) bool
	RetryPolicyVersion      string
	MaxAttempts             int
	MaxElapsed              time.Duration
	InitialDelay, MaxDelay  time.Duration
	Jitter                  string
	MaxAcceptedPayloadBytes int64
}

// ValidateOptions add the result pair every first Run is admitted with (ADR-070). Only a supported pair is accepted.
type ValidateOptions struct {
	Run                     RunOptions
	ResultSchemaVersion     string
	ResultHashSpecification string
}

func (o RunOptions) supports() (service.SupportsPin, error) {
	if o.Supports == nil {
		return nil, importvalidate.ErrUnavailable
	}
	return func(origin pinport.NativeOrigin, policy domain.Policy, versionsJSON string) bool {
		return o.Supports(command.PinProfile{
			DataPolicyVersion: policy.DataPolicyVersion, RetentionPolicy: policy.RetentionPolicy,
			MaskingPolicyVersion: policy.MaskingPolicyVersion, EvidenceRetention: policy.EvidenceRetention,
			DeletionPolicyVersion: policy.DeletionPolicyVersion, VersionSetJSON: versionsJSON,
			Origin: command.PinOrigin{HashRule: origin.HashRule, ManifestSHA256: origin.ManifestSHA256, ProfileID: origin.ProfileID,
				EvidenceSHA256: origin.EvidenceSHA256, TermsID: origin.TermsID, TermsSHA256: origin.TermsSHA256},
		})
	}, nil
}

func (o RunOptions) policies() (normalizationrun.RetryPolicy, normalizationrun.DeliveryPolicy) {
	return normalizationrun.RetryPolicy{
		Version: o.RetryPolicyVersion, MaxAttempts: o.MaxAttempts, MaxElapsed: o.MaxElapsed,
		InitialDelay: o.InitialDelay, MaxDelay: o.MaxDelay, Jitter: o.Jitter,
	}, normalizationrun.DeliveryPolicy{MaxAcceptedPayloadBytes: o.MaxAcceptedPayloadBytes}
}

// NewValidator binds ValidateImportSession admission to the transaction Runner. It installs no route
// and no Worker. The caller supplies the owner and the Member revision already verified from a signed delegation.
// Each transaction takes the transition gate, then the Member lock, before any Session row is touched.
func NewValidator(pool *pgxpool.Pool, runner *database.Runner, options ValidateOptions) (importvalidate.Execute, error) {
	if pool == nil || runner == nil {
		return nil, importvalidate.ErrUnavailable
	}

	supports, err := options.Run.supports()
	if err != nil {
		return nil, err
	}
	retry, delivery := options.Run.policies()
	result := normalizationrun.ResultPin{
		SchemaVersion: options.ResultSchemaVersion, HashSpecificationVersion: options.ResultHashSpecification,
	}
	run := func(ctx context.Context, owner ident.OwnerID, revision int64, fn func(context.Context, port.ImportValidationStore) error) error {
		return runAdmission(ctx, pool, runner, importvalidate.ErrOutcomeUnknown, func(ctx context.Context, scope *database.Scope) error {
			if err := store.LockValidateMember(ctx, pool, scope, int64(owner), revision); err != nil {
				return err
			}
			return fn(ctx, store.New(pool, scope))
		})
	}
	validator, err := service.NewValidator(run, supports, result, retry, delivery, time.Now, newRunIDs)
	if err != nil {
		return nil, err
	}

	return func(ctx context.Context, cmd importvalidate.Command) (importsession.SessionView, error) {
		return validator.Execute(ctx, cmd)
	}, nil
}

// runAdmission runs one admission of a Run behind the transition gate. The callback takes the Member lock of its
// operation before it touches a row, and outcomeUnknown is what the operation reports for an unanswered commit.
func runAdmission(
	ctx context.Context, pool *pgxpool.Pool, runner *database.Runner, outcomeUnknown error,
	admitWithTx func(context.Context, *database.Scope) error,
) error {
	var decisionErr error
	err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
		decisionErr = store.RequireOpenTransition(ctx, pool, scope)
		if decisionErr != nil {
			return decisionErr
		}

		decisionErr = admitWithTx(ctx, scope)
		return decisionErr
	})
	switch {
	case err == nil:
		return nil
	case errors.Is(err, database.ErrCommitUnknown):
		return outcomeUnknown
	case errors.Is(err, database.ErrRollbackCleanup):
		return importvalidate.ErrUnavailable
	case decisionErr != nil:
		return decisionErr
	case ctx.Err() != nil:
		return ctx.Err()
	default:
		return importvalidate.ErrUnavailable
	}
}

// newRunIDs draws three random version-4 UUIDs. They are discarded when the request replays.
func newRunIDs() (service.ValidationIDs, error) {
	var ids [3]string
	for i := range ids {
		id, err := identity.RandomUUID()
		if err != nil {
			return service.ValidationIDs{}, err
		}
		ids[i] = id
	}

	return service.ValidationIDs{RunID: ids[0], DispatchID: ids[1], AttemptToken: ids[2]}, nil
}
