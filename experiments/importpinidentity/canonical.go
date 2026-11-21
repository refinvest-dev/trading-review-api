package importpinidentity

import (
	"slices"
	"unicode/utf16"
	"unicode/utf8"
)

type orderedKey struct {
	text  string
	units []uint16
}

func appendObject(target []byte, node object) []byte {
	keys := make([]orderedKey, 0, len(node))
	for key := range node {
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
		target = appendString(target, key.text)
		target = append(target, ':')
		field := node[key.text]
		if field.members != nil {
			target = appendObject(target, field.members)
		} else {
			target = appendString(target, field.text)
		}
	}
	return append(target, '}')
}

func appendString(target []byte, text string) []byte {
	const hex = "0123456789abcdef"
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
				// Keep slash, HTML characters, U+2028/U+2029 and valid Unicode as UTF-8.
				target = utf8.AppendRune(target, character)
			}
		}
	}
	return append(target, '"')
}
