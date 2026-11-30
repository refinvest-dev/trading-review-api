package book

import (
	"strings"
	"unicode/utf8"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/timezone"
)

// ValidReviewTimezone keeps the existing Book API backed by the shared pinned catalog.
func ValidReviewTimezone(name string) bool {
	return timezone.Valid(name)
}

// ValidReviewTimezoneText checks shape without choosing which names may be used for new Books.
func ValidReviewTimezoneText(name string) bool {
	return utf8.ValidString(name) && strings.IndexByte(name, 0) < 0 && strings.TrimSpace(name) != ""
}
