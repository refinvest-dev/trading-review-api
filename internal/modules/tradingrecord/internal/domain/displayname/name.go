// Package displayname owns the Account/Book display-name value rule.
package displayname

import (
	"errors"
	"strings"
	"unicode/utf8"
)

var ErrInvalid = errors.New("invalid display name")

// Validate preserves the original text and uses the storage character limit.
// Wire adapters enforce any operation-specific limits before calling the use case.
func Validate(value string) error {
	if !utf8.ValidString(value) || strings.IndexByte(value, 0) >= 0 {
		return ErrInvalid
	}

	if n := utf8.RuneCountInString(value); n < 1 || n > 100 {
		return ErrInvalid
	}

	return nil
}
