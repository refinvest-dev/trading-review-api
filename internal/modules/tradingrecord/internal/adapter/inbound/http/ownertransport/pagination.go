package ownertransport

import (
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ParseListPagination applies one URL decode and defaults for omitted keys.
// A caller that forbids a bare question mark also checks URL.ForceQuery.
func ParseListPagination(raw string) (page int64, size int32, ok bool) {
	if raw != "" {
		for _, part := range strings.Split(raw, "&") {
			if part == "" || !strings.Contains(part, "=") {
				return 0, 0, false
			}
		}
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return 0, 0, false
	}

	size = 20
	for key, entries := range values {
		if !utf8.ValidString(key) || (key != "page" && key != "size") || len(entries) != 1 {
			return 0, 0, false
		}

		text := entries[0]
		number, err := strconv.ParseInt(text, 10, 32)
		if err != nil || !utf8.ValidString(text) || strconv.FormatInt(number, 10) != text || number < 0 {
			return 0, 0, false
		}
		if key == "page" {
			page = number
		} else {
			if number < 1 || number > 100 {
				return 0, 0, false
			}
			size = int32(number)
		}
	}
	return page, size, true
}
