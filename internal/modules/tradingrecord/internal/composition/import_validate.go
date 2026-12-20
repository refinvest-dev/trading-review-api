package composition

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// ImportValidateOptions are startup-validated, immutable inputs. Supports answers from the approved catalog
// loaded at startup whether it holds exactly the stored pin (policy, origin and version document; the archive
// bodies are not part of the question). It never reads the current configuration.
type ImportValidateOptions struct {
	Supports func(command.PinProfile) bool
	// The result pair every new Run is admitted with (ADR-070). Only a supported pair is accepted.
	ResultSchemaVersion     string
	ResultHashSpecification string
	RetryPolicyVersion      string
	MaxAttempts             int
	MaxElapsed              time.Duration
	InitialDelay, MaxDelay  time.Duration
	Jitter                  string
	MaxAcceptedPayloadBytes int64
}

// NewImportValidator binds ValidateImportSession admission to the transaction Runner. It installs no route.
// Each transaction takes the transition gate, then the Member lock, before any Session row is touched.
func NewImportValidator(pool *pgxpool.Pool, runner *database.Runner, options ImportValidateOptions) (importvalidate.Execute, error) {
	if pool == nil || runner == nil {
		return nil, importvalidate.ErrUnavailable
	}

	if options.Supports == nil {
		return nil, importvalidate.ErrUnavailable
	}
	supports := func(origin pinport.NativeOrigin, policy importing.Policy, versionsJSON string) bool {
		return options.Supports(command.PinProfile{
			DataPolicyVersion: policy.DataPolicyVersion, RetentionPolicy: policy.RetentionPolicy,
			MaskingPolicyVersion: policy.MaskingPolicyVersion, EvidenceRetention: policy.EvidenceRetention,
			DeletionPolicyVersion: policy.DeletionPolicyVersion, VersionSetJSON: versionsJSON,
			Origin: command.PinOrigin{HashRule: origin.HashRule, ManifestSHA256: origin.ManifestSHA256, ProfileID: origin.ProfileID,
				EvidenceSHA256: origin.EvidenceSHA256, TermsID: origin.TermsID, TermsSHA256: origin.TermsSHA256},
		})
	}

	retry := normalization.RetryPolicy{
		Version: options.RetryPolicyVersion, MaxAttempts: options.MaxAttempts, MaxElapsed: options.MaxElapsed,
		InitialDelay: options.InitialDelay, MaxDelay: options.MaxDelay, Jitter: options.Jitter,
	}
	delivery := normalization.DeliveryPolicy{MaxAcceptedPayloadBytes: options.MaxAcceptedPayloadBytes}
	result := normalization.ResultPin{
		SchemaVersion: options.ResultSchemaVersion, HashSpecificationVersion: options.ResultHashSpecification,
	}
	validator, err := service.NewValidator(runImportValidation(pool, runner), supports, result, retry, delivery,
		systemClock, newValidationIDs)
	if err != nil {
		return nil, err
	}

	return func(ctx context.Context, cmd importvalidate.Command) (importsession.SessionView, error) {
		return validator.Execute(ctx, cmd)
	}, nil
}

func runImportValidation(pool *pgxpool.Pool, runner *database.Runner) service.RunImportValidation {
	return func(ctx context.Context, owner account.OwnerID, revision int64, fn func(context.Context, persistence.ImportValidationStore) error) error {
		var decisionErr error
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			decisionErr = store.RequireOpenTransition(ctx, pool, scope)
			if decisionErr != nil {
				return decisionErr
			}

			decisionErr = store.LockValidateMember(ctx, pool, scope, int64(owner), revision)
			if decisionErr != nil {
				return decisionErr
			}

			decisionErr = fn(ctx, store.New(pool, scope))
			return decisionErr
		})
		switch {
		case err == nil:
			return nil
		case errors.Is(err, database.ErrCommitUnknown):
			return importvalidate.ErrOutcomeUnknown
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
}
