// Package canonicaljson writes the RFC 8785 form that Trading Review documents are hashed under.
// It is pure: no I/O and no business rule. A module that hashes under its own contract keeps the
// rules about which spellings are normalized before this form is applied.
package canonicaljson

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// MaxSafeInteger is the largest number the form holds.
const MaxSafeInteger = 1<<53 - 1

var (
	// ErrNumber refuses a number that is not a non-negative safe integer.
	ErrNumber = errors.New("canonical JSON: unsupported number")
	// ErrValue refuses a Go type, a string or a text the form cannot hold.
	ErrValue = errors.New("canonical JSON: unsupported value")
)

var integerText = regexp.MustCompile(`^(0|[1-9][0-9]{0,15})$`)

// ControlHex is the digit set of the \u escapes written for control characters.
type ControlHex string

const (
	ControlLower ControlHex = "0123456789abcdef"
	ControlUpper ControlHex = "0123456789ABCDEF"
)

// IsInteger reports whether text spells a non-negative integer without sign, fraction, exponent or
// leading zero. It does not check the safe range.
func IsInteger(text string) bool { return integerText.MatchString(text) }

// Marshal serializes nil, bool, string, json.Number, []any and map[string]any. Only non-negative safe
// integers are numbers.
func Marshal(value any) ([]byte, error) { return appendValue(nil, value) }

// Hash is the lower-case SHA-256 of the canonical form.
func Hash(value any) (string, error) {
	raw, err := Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// Decode reads a stored JSON value into the types Marshal accepts, keeping numbers exact. It is not a
// strict reader of an untrusted document: a duplicate key keeps its last value.
func Decode(text string) (any, error) {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, ErrValue
	}
	return value, nil
}

// CompareUTF16 orders strings by UTF-16 code units, as JCS does; byte order differs for U+E000 and above.
func CompareUTF16(a, b string) int {
	return slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
}

// SortedKeys returns the property names of an object in canonical order.
func SortedKeys(object map[string]any) []string {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, CompareUTF16)
	return keys
}

// AppendString writes a quoted string that escapes only the characters JSON requires.
func AppendString(target []byte, text string, digits ControlHex) ([]byte, error) {
	if !utf8.ValidString(text) {
		return nil, ErrValue
	}
	target = append(target, '"')
	for _, character := range text {
		switch character {
		case '"', '\\':
			target = append(target, '\\', byte(character))
		case '\b':
			target = append(target, '\\', 'b')
		case '\f':
			target = append(target, '\\', 'f')
		case '\n':
			target = append(target, '\\', 'n')
		case '\r':
			target = append(target, '\\', 'r')
		case '\t':
			target = append(target, '\\', 't')
		default:
			if character < 0x20 {
				target = append(target, '\\', 'u', '0', '0', digits[character>>4], digits[character&0xf])
			} else {
				target = utf8.AppendRune(target, character)
			}
		}
	}
	return append(target, '"'), nil
}

func appendValue(out []byte, value any) ([]byte, error) {
	var err error
	switch v := value.(type) {
	case nil:
		return append(out, "null"...), nil
	case bool:
		return strconv.AppendBool(out, v), nil
	case string:
		return AppendString(out, v, ControlLower)
	case json.Number:
		n, parseErr := strconv.ParseUint(string(v), 10, 64)
		if !integerText.MatchString(string(v)) || parseErr != nil || n > MaxSafeInteger {
			return nil, ErrNumber
		}
		return append(out, v...), nil
	case []any:
		out = append(out, '[')
		for i, item := range v {
			if i > 0 {
				out = append(out, ',')
			}
			if out, err = appendValue(out, item); err != nil {
				return nil, err
			}
		}
		return append(out, ']'), nil
	case map[string]any:
		out = append(out, '{')
		for i, key := range SortedKeys(v) {
			if i > 0 {
				out = append(out, ',')
			}
			if out, err = AppendString(out, key, ControlLower); err != nil {
				return nil, err
			}
			out = append(out, ':')
			if out, err = appendValue(out, v[key]); err != nil {
				return nil, err
			}
		}
		return append(out, '}'), nil
	}
	return nil, ErrValue
}
