package importpinidentity

import (
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"
)

type object map[string]value

// A nonnil members map denotes an object, including an empty one.
type value struct {
	text    string
	members object
}

func parse(raw string) (object, error) {
	if len(raw) > MaxInputBytes {
		return nil, ErrLimit
	}
	if !utf8.ValidString(raw) {
		return nil, ErrUnicode
	}
	if strings.HasPrefix(raw, "\ufeff") {
		return nil, ErrJSON
	}
	if err := preflightJSON(raw); err != nil {
		return nil, err
	}

	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	start, err := decoder.Token()
	if err != nil {
		return nil, ErrJSON
	}
	if start != json.Delim('{') {
		return nil, ErrShape
	}
	root, err := readObject(decoder)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, ErrJSON
	}
	return root, nil
}

func readObject(decoder *json.Decoder) (object, error) {
	node := make(object)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, ErrJSON
		}
		key, ok := token.(string)
		if !ok {
			return nil, ErrJSON
		}
		if _, present := node[key]; present {
			return nil, ErrDuplicateKey
		}
		if len(node) >= MaxTerms {
			return nil, ErrLimit
		}

		token, err = decoder.Token()
		if err != nil {
			return nil, ErrJSON
		}
		switch token := token.(type) {
		case string:
			node[key] = value{text: token}
		case json.Delim:
			if token != '{' {
				return nil, ErrShape
			}
			child, err := readObject(decoder)
			if err != nil {
				return nil, err
			}
			node[key] = value{members: child}
		default:
			return nil, ErrShape
		}
	}

	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') {
		return nil, ErrJSON
	}
	return node, nil
}

// Bound nesting before allocation and reject surrogate loss before encoding/json
// can replace invalid escapes with the otherwise valid U+FFFD character.
func preflightJSON(raw string) error {
	depth := 0
	quoted := false
	for index := 0; index < len(raw); index++ {
		character := raw[index]
		if !quoted {
			switch character {
			case '"':
				quoted = true
			case '{', '[':
				depth++
				if depth > MaxDepth {
					return ErrLimit
				}
			case '}', ']':
				depth--
			}
			continue
		}
		if character == '"' {
			quoted = false
			continue
		}
		if character != '\\' {
			continue
		}

		index++
		if index >= len(raw) {
			return ErrJSON
		}
		if raw[index] != 'u' {
			continue // The JSON decoder validates ordinary escape syntax.
		}
		unit, ok := hexUnit(raw, index+1)
		if !ok {
			return ErrJSON
		}
		index += 4
		if unit >= 0xdc00 && unit <= 0xdfff {
			return ErrUnicode
		}
		if unit < 0xd800 || unit > 0xdbff {
			continue
		}
		if index+2 >= len(raw) || raw[index+1:index+3] != "\\u" {
			return ErrUnicode
		}
		low, ok := hexUnit(raw, index+3)
		if !ok {
			return ErrJSON
		}
		if low < 0xdc00 || low > 0xdfff {
			return ErrUnicode
		}
		index += 6
	}
	return nil
}

func hexUnit(raw string, start int) (uint16, bool) {
	if start+4 > len(raw) {
		return 0, false
	}
	var unit uint16
	for _, character := range raw[start : start+4] {
		var digit uint16
		switch {
		case character >= '0' && character <= '9':
			digit = uint16(character - '0')
		case character >= 'a' && character <= 'f':
			digit = uint16(character-'a') + 10
		case character >= 'A' && character <= 'F':
			digit = uint16(character-'A') + 10
		default:
			return 0, false
		}
		unit = unit<<4 | digit
	}
	return unit, true
}
