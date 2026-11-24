// Package strictjson checks bounded protocol objects without field coercion or Unicode repair.
package strictjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

var ErrInvalid = errors.New("invalid JSON object")

// Object rejects duplicate/unknown/case-variant names and malformed Unicode.
// Callers own byte limits, required fields and scalar types; no business profile lives here.
func Object(data []byte, names ...string) (map[string]json.RawMessage, error) {
	if !utf8.Valid(data) || !validEscapes(data) {
		return nil, ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if opening, err := decoder.Token(); err != nil || opening != json.Delim('{') {
		return nil, ErrInvalid
	}
	allowed := make(map[string]bool, len(names))
	for _, name := range names {
		allowed[name] = true
	}

	values := make(map[string]json.RawMessage)
	for decoder.More() {
		field, err := decoder.Token()
		name, ok := field.(string)
		if err != nil || !ok || !allowed[name] || values[name] != nil {
			return nil, ErrInvalid
		}
		var raw json.RawMessage
		if decoder.Decode(&raw) != nil {
			return nil, ErrInvalid
		}
		values[name] = raw
	}
	if closing, err := decoder.Token(); err != nil || closing != json.Delim('}') {
		return nil, ErrInvalid
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return nil, ErrInvalid
	}

	return values, nil
}

// encoding/json repairs unmatched UTF-16 escapes. Reject those before decoding,
// while preserving both valid surrogate pairs and a legitimate U+FFFD character.
func validEscapes(data []byte) bool {
	inString := false
	for i := 0; i < len(data); i++ {
		if data[i] == '"' {
			inString = !inString
			continue
		}
		if !inString || data[i] != '\\' {
			continue
		}
		i++
		if i >= len(data) {
			return false
		}
		if data[i] != 'u' {
			continue
		}
		value, ok := codeUnit(data, i+1)
		if !ok || value >= 0xdc00 && value <= 0xdfff {
			return false
		}
		i += 4
		if value < 0xd800 || value > 0xdbff {
			continue
		}
		if i+6 >= len(data) || data[i+1] != '\\' || data[i+2] != 'u' {
			return false
		}
		low, ok := codeUnit(data, i+3)
		if !ok || low < 0xdc00 || low > 0xdfff {
			return false
		}
		i += 6
	}
	return !inString
}

func codeUnit(data []byte, offset int) (uint16, bool) {
	if offset+4 > len(data) {
		return 0, false
	}
	var value uint16
	for _, b := range data[offset : offset+4] {
		value <<= 4
		switch {
		case b >= '0' && b <= '9':
			value += uint16(b - '0')
		case b >= 'a' && b <= 'f':
			value += uint16(b-'a') + 10
		case b >= 'A' && b <= 'F':
			value += uint16(b-'A') + 10
		default:
			return 0, false
		}
	}
	return value, true
}
