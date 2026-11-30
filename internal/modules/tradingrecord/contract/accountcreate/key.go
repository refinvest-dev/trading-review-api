package accountcreate

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"

// ValidKey reports whether the opaque Account creation key has its wire form.
func ValidKey(key string) bool {
	return idempotency.ValidKey(key)
}
