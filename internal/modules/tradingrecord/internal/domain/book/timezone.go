package book

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/timezone"

// ValidReviewTimezone keeps the existing Book API backed by the shared pinned catalog.
func ValidReviewTimezone(name string) bool {
	return timezone.Valid(name)
}
