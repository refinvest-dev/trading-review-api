// Package displayname owns the Account/Book display-name value rule.
package displayname

import (
	"errors"
	"strings"
	"unicode/utf8"
)

var ErrInvalid = errors.New("invalid display name")

// Validate preserves the original text; the wire and PostgreSQL count characters, not bytes or UTF-16 units.
func Validate(value string) error {
	if !utf8.ValidString(value) || strings.IndexByte(value, 0) >= 0 {
		return ErrInvalid
	}

	if n := utf8.RuneCountInString(value); n < 1 || n > 100 {
		return ErrInvalid
	}

	return nil
}
