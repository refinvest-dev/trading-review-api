package composition

import (
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	importhttp "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func NewImportArtifactUploadHTTP(
	pool *pgxpool.Pool, runner *database.Runner, admission OwnerAdmissionOptions, options importing.LocalUploadOptions,
) (http.Handler, func() error, error) {
	local, err := importing.NewLocalUploader(pool, runner, options)
	if err != nil {
		return nil, nil, err
	}

	admission.UploadArtifact = local.UploadSession
	for i, caller := range admission.Callers {
		admission.Callers[i] = OwnerAdmissionCaller{
			ID: caller.ID, Credentials: caller.Credentials, UploadArtifactAllowed: caller.UploadArtifactAllowed,
		}
	}
	gate, close, err := prepareOwnerAdmission(admission)
	if err != nil {
		_ = local.Close()
		return nil, nil, owneradmission.ErrConfig
	}
	handler, err := importhttp.New(importhttp.Options{Timeout: admission.RequestTimeout, Upload: gate.UploadImportArtifactInput})
	if err != nil {
		close()
		_ = local.Close()
		return nil, nil, err
	}
	return handler, func() error {
		close()
		return local.Close()
	}, nil
}
