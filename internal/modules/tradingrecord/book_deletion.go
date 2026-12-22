package tradingrecord

import (
	"net/http"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
)

func NewBookDeletionHTTP(admit owneradmission.DeleteBook, timeout time.Duration) (http.Handler, error) {
	return composition.NewBookDeletionHTTP(admit, timeout)
}
