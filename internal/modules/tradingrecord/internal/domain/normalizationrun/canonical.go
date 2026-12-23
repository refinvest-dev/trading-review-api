// Package normalizationrun owns the pure identity, hash and key rules of a NormalizationRun admission and reads
// back what an admission stored. Import creates a Run with it and Normalization executes that Run (ADR-0008).
// It has no SQL, HTTP or clock; Core's V1 contract is reproduced byte for byte.
package normalizationrun

import (
	"errors"
	"slices"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

var ErrInvalidValue = errors.New("invalid normalization value")

// canonical encodes the RFC 8785 subset the V1 contract uses: strings, int64, []any and map[string]any.
// Object keys are ordered by UTF-16 code units. Only the characters JSON requires are escaped.
func canonical(value any) ([]byte, error) {
	return appendValue(nil, value, controlLower)
}

type controlHex = canonicaljson.ControlHex

const (
	controlLower = canonicaljson.ControlLower
	controlUpper = canonicaljson.ControlUpper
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
	target, err := canonicaljson.AppendString(target, text, hex)
	if err != nil {
		return nil, ErrInvalidValue
	}
	return target, nil
}
