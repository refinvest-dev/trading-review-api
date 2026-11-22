package composition

import (
	"context"
	"errors"
	"io"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/importpins"
)

// NewImportPinResolver performs explicit bounded preparation, not server startup.
func NewImportPinResolver(
	ctx context.Context,
	releaseSHA256 string,
	inventory []string,
	open func(context.Context, string) (io.ReadCloser, error),
	builds command.PinBuildBindings,
	verify func(context.Context, command.PinSupportBinding) error,
) (func(context.Context, *string) (command.PinProfile, error), error) {
	provider, err := importpins.LoadProvider(ctx, inventory, open, importpins.SupplyTrust{
		ReleaseSHA256: releaseSHA256, Builds: builds, VerifySupport: verify,
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, context.Canceled
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, context.DeadlineExceeded
		}
		return nil, command.ErrUnavailable
	}
	return provider.Resolve, nil
}
