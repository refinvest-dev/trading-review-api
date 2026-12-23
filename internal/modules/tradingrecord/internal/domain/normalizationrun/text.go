package normalizationrun

import (
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

const maxTextDepth = 16

// CanonicalText returns the canonical form of a strict JSON text made of objects, arrays, strings and
// integers. Duplicate keys, other scalar kinds, replacement characters and trailing data are rejected.
// Control characters use Jackson's upper-case \u escapes so the text matches what Core stored.
func CanonicalText(raw string) (string, error) {
	value, err := parseText(raw)
	if err != nil {
		return "", err
	}
	text, err := appendValue(nil, value, controlUpper)
	if err != nil {
		return "", ErrInvalidValue
	}
	return string(text), nil
}

// CanonicalField returns the canonical text of one top-level member of a JSON object.
func CanonicalField(raw, field string) (string, error) {
	value, err := parseText(raw)
	if err != nil {
		return "", err
	}
	object, ok := value.(map[string]any)
	if !ok {
		return "", ErrInvalidValue
	}
	member, ok := object[field]
	if !ok {
		return "", ErrInvalidValue
	}
	text, err := appendValue(nil, member, controlUpper)
	if err != nil {
		return "", ErrInvalidValue
	}
	return string(text), nil
}

func parseText(raw string) (any, error) {
	if !utf8.ValidString(raw) || strings.HasPrefix(raw, "\xef\xbb\xbf") || strings.ContainsRune(raw, utf8.RuneError) {
		return nil, ErrInvalidValue
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	value, err := parseValue(decoder, 1)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, ErrInvalidValue
	}
	return value, nil
}

func parseValue(decoder *json.Decoder, depth int) (any, error) {
	if depth > maxTextDepth {
		return nil, ErrInvalidValue
	}
	token, err := decoder.Token()
	if err != nil {
		return nil, ErrInvalidValue
	}
	switch typed := token.(type) {
	case string:
		// The decoder turns a lone surrogate escape into U+FFFD; that is not a value Core accepts.
		if strings.ContainsRune(typed, utf8.RuneError) {
			return nil, ErrInvalidValue
		}
		return typed, nil
	case json.Number:
		number, err := strconv.ParseInt(typed.String(), 10, 64)
		if err != nil {
			return nil, ErrInvalidValue
		}
		return number, nil
	case json.Delim:
		if typed == '[' {
			items := []any{}
			for decoder.More() {
				item, err := parseValue(decoder, depth+1)
				if err != nil {
					return nil, err
				}
				items = append(items, item)
			}
			if _, err := decoder.Token(); err != nil {
				return nil, ErrInvalidValue
			}
			return items, nil
		}
		members := map[string]any{}
		for decoder.More() {
			key, err := decoder.Token()
			name, ok := key.(string)
			if err != nil || !ok || strings.ContainsRune(name, utf8.RuneError) {
				return nil, ErrInvalidValue
			}
			if _, duplicate := members[name]; duplicate {
				return nil, ErrInvalidValue
			}
			member, err := parseValue(decoder, depth+1)
			if err != nil {
				return nil, err
			}
			members[name] = member
		}
		if _, err := decoder.Token(); err != nil {
			return nil, ErrInvalidValue
		}
		return members, nil
	default:
		return nil, ErrInvalidValue
	}
}
