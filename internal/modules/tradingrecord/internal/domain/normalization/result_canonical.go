package normalization

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// Result documents are decoded into nil, bool, string, json.Number, []any and map[string]any. This file is the
// canonical form ADR-066 hashes; unlike the identity form it has booleans, nulls and exact numbers.

const maxSafeInteger = 1<<53 - 1

// Decimal and instant normalization applies only to these public property names.
var (
	decimalKeys = map[string]bool{"value": true, "amount": true, "actual": true, "expected": true,
		"absoluteDelta": true, "tolerance": true}
	timeKeys = map[string]bool{"earliestObservedAt": true, "latestObservedAt": true, "occurredAt": true,
		"openedAt": true, "closedAt": true}
	decimalText = regexp.MustCompile(`^([+-]?)(\d*)(?:\.(\d*))?(?:[eE]([+-]?\d{1,4}))?$`)
	integerText = regexp.MustCompile(`^(0|[1-9][0-9]{0,15})$`)
)

// Normalize returns a copy with canonical decimal and instant spellings.
func Normalize(value any) (any, error) { return normalize(value, "") }

func normalize(value any, key string) (any, error) {
	if key == "allowlistedFields" {
		return value, nil
	}
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for name, item := range v {
			normalized, err := normalize(item, name)
			if err != nil {
				return nil, err
			}
			out[name] = normalized
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			normalized, err := normalize(item, "")
			if err != nil {
				return nil, err
			}
			out[i] = normalized
		}
		return out, nil
	case string:
		if decimalKeys[key] {
			return canonicalDecimal(v)
		}
		if timeKeys[key] {
			return canonicalInstant(v)
		}
	}
	return value, nil
}

func canonicalDecimal(text string) (string, error) {
	parts := decimalText.FindStringSubmatch(text)
	if parts == nil || parts[2]+parts[3] == "" || len(text) > 1024 {
		return "", resultError(SchemaUnsupported)
	}
	exponent := 0
	if parts[4] != "" {
		exponent, _ = strconv.Atoi(parts[4])
	}
	if exponent > 1000 || exponent < -1000 {
		return "", resultError(SchemaUnsupported)
	}

	digits := parts[2] + parts[3]
	point := len(parts[2]) + exponent
	if point < 0 {
		digits, point = strings.Repeat("0", -point)+digits, 0
	}
	if point > len(digits) {
		digits += strings.Repeat("0", point-len(digits))
	}
	integer := strings.TrimLeft(digits[:point], "0")
	fraction := strings.TrimRight(digits[point:], "0")

	if integer == "" && fraction == "" {
		return "0", nil
	}
	if integer == "" {
		integer = "0"
	}
	if fraction != "" {
		integer += "." + fraction
	}
	if parts[1] == "-" {
		integer = "-" + integer
	}
	return integer, nil
}

func canonicalInstant(text string) (string, error) {
	instant, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return "", resultError(SchemaUnsupported)
	}
	return instant.UTC().Format("2006-01-02T15:04:05.999999999Z"), nil
}

// Canonical serializes a result value. Only non-negative safe integers are numbers.
func Canonical(value any) ([]byte, error) { return appendCanonical(nil, value) }

// CanonicalHash is the lower-case SHA-256 of the canonical form.
func CanonicalHash(value any) (string, error) {
	raw, err := Canonical(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func appendCanonical(out []byte, value any) ([]byte, error) {
	var err error
	switch v := value.(type) {
	case nil:
		return append(out, "null"...), nil
	case bool:
		return strconv.AppendBool(out, v), nil
	case string:
		return appendResultString(out, v)
	case json.Number:
		n, parseErr := strconv.ParseUint(string(v), 10, 64)
		if !integerText.MatchString(string(v)) || parseErr != nil || n > maxSafeInteger {
			return nil, resultError(CountMismatch)
		}
		return append(out, v...), nil
	case []any:
		out = append(out, '[')
		for i, item := range v {
			if i > 0 {
				out = append(out, ',')
			}
			if out, err = appendCanonical(out, item); err != nil {
				return nil, err
			}
		}
		return append(out, ']'), nil
	case map[string]any:
		out = append(out, '{')
		for i, key := range sortedKeys(v) {
			if i > 0 {
				out = append(out, ',')
			}
			if out, err = appendResultString(out, key); err != nil {
				return nil, err
			}
			out = append(out, ':')
			if out, err = appendCanonical(out, v[key]); err != nil {
				return nil, err
			}
		}
		return append(out, '}'), nil
	}
	return nil, resultError(SchemaUnsupported)
}

// appendResultString writes a string the way the identity canonical form does.
func appendResultString(out []byte, text string) ([]byte, error) {
	out, err := appendString(out, text, controlLower)
	if err != nil {
		return nil, resultError(SchemaUnsupported)
	}
	return out, nil
}

// compareUTF16 orders strings by UTF-16 code units, as JCS and Core do; byte order differs for U+E000 and above.
func compareUTF16(a, b string) int {
	return slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
}

func sortedKeys(object map[string]any) []string {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, compareUTF16)
	return keys
}

// DecodeStored reads a stored staged value, keeping numbers exact.
func DecodeStored(text string) (any, error) {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, resultError(SchemaUnsupported)
	}
	return value, nil
}

// SortKey is the stored order of a staged item: its identity in UTF-16BE, hex encoded.
func SortKey(identity string) string {
	units := utf16.Encode([]rune(identity))
	raw := make([]byte, 0, 2*len(units))
	for _, unit := range units {
		raw = append(raw, byte(unit>>8), byte(unit))
	}
	return hex.EncodeToString(raw)
}

func sameValue(a, b any) bool {
	left, errLeft := Canonical(a)
	right, errRight := Canonical(b)
	return errLeft == nil && errRight == nil && string(left) == string(right)
}
