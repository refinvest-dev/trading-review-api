// Package normalization owns the pure identity, hash and key rules of a NormalizationRun admission.
// It has no SQL, HTTP or clock; Core's V1 contract is reproduced byte for byte.
package normalization

import (
	"errors"
	"slices"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"
)

var ErrInvalidValue = errors.New("invalid normalization value")

// canonical encodes the RFC 8785 subset the V1 contract uses: strings, int64, []any and map[string]any.
// Object keys are ordered by UTF-16 code units. Only the characters JSON requires are escaped.
func canonical(value any) ([]byte, error) {
	return appendValue(nil, value, controlLower)
}

type controlHex string

const (
	controlLower controlHex = "0123456789abcdef"
	controlUpper controlHex = "0123456789ABCDEF"
)

func appendValue(target []byte, value any, hex controlHex) ([]byte, error) {
	switch typed := value.(type) {
	case string:
		return appendString(target, typed, hex)
	case int64:
		return strconv.AppendInt(target, typed, 10), nil
	case []any:
		target = append(target, '[')
		for index, item := range typed {
			if index != 0 {
				target = append(target, ',')
			}
			var err error
			if target, err = appendValue(target, item, hex); err != nil {
				return nil, err
			}
		}
		return append(target, ']'), nil
	case map[string]any:
		return appendObject(target, typed, hex)
	default:
		return nil, ErrInvalidValue
	}
}

type orderedKey struct {
	text  string
	units []uint16
}

func appendObject(target []byte, node map[string]any, hex controlHex) ([]byte, error) {
	keys := make([]orderedKey, 0, len(node))
	for key := range node {
		if !utf8.ValidString(key) {
			return nil, ErrInvalidValue
		}
		keys = append(keys, orderedKey{text: key, units: utf16.Encode([]rune(key))})
	}
	slices.SortFunc(keys, func(left, right orderedKey) int {
		return slices.Compare(left.units, right.units)
	})

	target = append(target, '{')
	for index, key := range keys {
		if index != 0 {
			target = append(target, ',')
		}
		target, _ = appendString(target, key.text, hex)
		target = append(target, ':')
		var err error
		if target, err = appendValue(target, node[key.text], hex); err != nil {
			return nil, err
		}
	}
	return append(target, '}'), nil
}

func appendString(target []byte, text string, hex controlHex) ([]byte, error) {
	if !utf8.ValidString(text) {
		return nil, ErrInvalidValue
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
				target = append(target, '\\', 'u', '0', '0', hex[character>>4], hex[character&0xf])
			} else {
				target = utf8.AppendRune(target, character)
			}
		}
	}
	return append(target, '"'), nil
}
