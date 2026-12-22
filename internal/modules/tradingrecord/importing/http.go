package importing

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/http/importsession"

// MaxSessionListResponseBytes is the ceiling supported by the Core relay decoder.
const MaxSessionListResponseBytes = 128 << 20

type (
	HTTPOptions = importsession.Options
	HTTPHandler = importsession.Handler
)

// NewHTTP prepares the selected ImportSession operations for an admission that
// already checks delegation and authority. It mounts no route; Matches lets the
// caller select the handler.
func NewHTTP(options HTTPOptions) (*HTTPHandler, error) {
	return importsession.New(options)
}
