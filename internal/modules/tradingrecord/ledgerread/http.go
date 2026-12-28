package ledgerread

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ledgerread/internal/adapter/http/ledgerrevision"

// MaxListResponseBytes is the largest response budget that Main accepts for the list, as for the ImportSession list.
const MaxListResponseBytes = 128 << 20

type (
	HTTPOptions = ledgerrevision.Options
	HTTPHandler = ledgerrevision.Handler
)

// NewHTTP prepares the selected reads for an admission that already checks delegation and authority. It
// mounts no route; Matches lets the caller select the handler.
func NewHTTP(options HTTPOptions) (*HTTPHandler, error) {
	return ledgerrevision.New(options)
}
