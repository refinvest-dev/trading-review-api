// Package timezone validates IANA names using a pinned catalog without runtime I/O.
package timezone

import (
	_ "embed"
	"strings"
)

// Names from Go 1.27.3 zoneinfo.zip, not timezone rules.
// SHA-256: f19bc5fd1c91d82ab3385221111534039d5d703397f9a71e5c20678720992738.
//
//go:embed iana_names.txt
var ianaNames string

func Valid(name string) bool {
	return name != "" && !strings.ContainsAny(name, "\r\n\x00") && strings.Contains(ianaNames, "\n"+name+"\n")
}
