package ownerread

import (
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/adapter/http/ownerquery"
)

type HTTPOptions = ownerquery.Options

// NewHTTP prepares the selected reads for an admission that already checks
// delegation and authority. It mounts no route.
func NewHTTP(options HTTPOptions) (http.Handler, error) {
	handler, err := ownerquery.New(options)
	if err != nil {
		return nil, err
	}

	return handler, nil
}
