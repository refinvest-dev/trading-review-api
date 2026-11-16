package book

import (
	_ "embed"
	"strings"
)

// Names only, extracted from Go 1.27.3's zoneinfo.zip. No timezone rules or runtime file lookup.
// SHA-256: f19bc5fd1c91d82ab3385221111534039d5d703397f9a71e5c20678720992738.
//
//go:embed iana_names.txt
var ianaNames string

// ValidReviewTimezone checks the pinned name catalog without runtime I/O.
func ValidReviewTimezone(name string) bool {
	return name != "" && !strings.ContainsAny(name, "\r\n\x00") && strings.Contains(ianaNames, "\n"+name+"\n")
}
