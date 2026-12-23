package domain

import "github.com/refinvest-dev/trading-review-api/internal/platform/ianazone"

// ValidReviewTimezone keeps the existing Book API backed by the shared pinned catalog.
func ValidReviewTimezone(name string) bool {
	return ianazone.Valid(name)
}
