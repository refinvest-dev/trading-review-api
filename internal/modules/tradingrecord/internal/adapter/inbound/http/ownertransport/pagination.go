package ownertransport

import "github.com/refinvest-dev/trading-review-api/internal/platform/httpinput"

// ParseListPagination applies one URL decode and defaults for omitted keys.
// A caller that forbids a bare question mark also checks URL.ForceQuery.
func ParseListPagination(raw string) (page int64, size int32, ok bool) {
	return httpinput.ListPagination(raw)
}
