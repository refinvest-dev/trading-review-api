package bootstrap

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importretry"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// importValidateRuntime holds the deployment values a Run fixes at admission: the result pair (ADR-070), and the
// RetryPolicy and result delivery policy (ADR-099). Nothing has a default, so a missing value stops startup instead
// of choosing one. The admission itself refuses a pair it does not support.
type importValidateRuntime struct {
	builds                  command.PinBuildBindings
	resultSchemaVersion     string
	resultHashSpecification string
	retryPolicyVersion      string
	maxAttempts             int
	maxElapsed              time.Duration
	initialDelay, maxDelay  time.Duration
	jitter                  string
	maxAcceptedPayloadBytes int64
}

func decodeImportValidateRuntime(raw []byte) (importValidateRuntime, error) {
	var result importValidateRuntime
	fields, err := requiredObject(raw,
		"producerArtifactSha256", "readerArtifactSha256", "computeArtifactSha256",
		"retryPolicyVersion", "maxAttempts", "maxElapsedSeconds", "initialDelaySeconds", "maxDelaySeconds", "jitter",
		"maxAcceptedPayloadBytes", "resultVersionPin")
	if err != nil {
		return result, err
	}
	if result.builds, err = decodeBuildBindings(fields); err != nil {
		return importValidateRuntime{}, err
	}
	pin, err := requiredObject(fields["resultVersionPin"], "resultSchemaVersion", "resultHashSpecificationVersion")
	if err != nil || json.Unmarshal(pin["resultSchemaVersion"], &result.resultSchemaVersion) != nil ||
		json.Unmarshal(pin["resultHashSpecificationVersion"], &result.resultHashSpecification) != nil {
		return importValidateRuntime{}, errOwnerRuntime
	}

	var maxElapsed, initialDelay, maxDelay int64
	if json.Unmarshal(fields["retryPolicyVersion"], &result.retryPolicyVersion) != nil ||
		json.Unmarshal(fields["maxAttempts"], &result.maxAttempts) != nil ||
		json.Unmarshal(fields["maxElapsedSeconds"], &maxElapsed) != nil ||
		json.Unmarshal(fields["initialDelaySeconds"], &initialDelay) != nil ||
		json.Unmarshal(fields["maxDelaySeconds"], &maxDelay) != nil ||
		json.Unmarshal(fields["jitter"], &result.jitter) != nil ||
		json.Unmarshal(fields["maxAcceptedPayloadBytes"], &result.maxAcceptedPayloadBytes) != nil {
		return importValidateRuntime{}, errOwnerRuntime
	}
	// Durations are whole seconds so the stored policy has one unambiguous ISO-8601 form.
	if maxElapsed < 1 || initialDelay < 1 || maxDelay < 1 ||
		maxElapsed > int64(24*time.Hour/time.Second) || maxDelay > int64(24*time.Hour/time.Second) || initialDelay > maxDelay {
		return importValidateRuntime{}, errOwnerRuntime
	}
	result.maxElapsed = time.Duration(maxElapsed) * time.Second
	result.initialDelay = time.Duration(initialDelay) * time.Second
	result.maxDelay = time.Duration(maxDelay) * time.Second

	return result, nil
}

// prepareImportValidateRuntime loads the approved catalog once and builds the admission, and the admission of an
// explicit retry when it is selected (ADR-110). Both use the same settings, so a retry follows the policies in force
// for new Runs. The catalog answers only whether a stored pin is exactly supported; it never selects a pin for a
// Session that already has one.
func prepareImportValidateRuntime(
	startup context.Context, pool *pgxpool.Pool, runner *database.Runner, selection ownerRuntime, pins config.ImportPins,
) (importvalidate.Execute, importretry.Execute, error) {
	prepare, cancel := context.WithTimeout(startup, pins.PrepareTimeout)
	defer cancel()

	catalog, err := importing.NewInstalledPinCatalog(prepare, importing.PinInstallationOptions{
		ArtifactDirectory: pins.ArtifactDirectory,
		ApprovalFile:      pins.ApprovalFile,
		ReleaseSHA256:     pins.ExpectedReleaseSHA256,
		ActualBuilds:      selection.importValidate.builds,
	})
	if cause := prepare.Err(); cause != nil {
		return nil, nil, cause
	}
	if err != nil {
		return nil, nil, err
	}

	settings := selection.importValidate
	run := importing.RunOptions{
		Supports:           catalog.Supports,
		RetryPolicyVersion: settings.retryPolicyVersion, MaxAttempts: settings.maxAttempts,
		MaxElapsed: settings.maxElapsed, InitialDelay: settings.initialDelay, MaxDelay: settings.maxDelay,
		Jitter: settings.jitter, MaxAcceptedPayloadBytes: settings.maxAcceptedPayloadBytes,
	}
	validate, err := importing.NewValidator(pool, runner, importing.ValidateOptions{
		Run:                 run,
		ResultSchemaVersion: settings.resultSchemaVersion, ResultHashSpecification: settings.resultHashSpecification,
	})
	if err != nil || !selection.importRetryEnabled {
		return validate, nil, err
	}
	retry, err := importing.NewRetrier(pool, runner, run)
	if err != nil {
		return nil, nil, err
	}
	return validate, retry, nil
}
