package normalization

import (
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

// Result documents are decoded into nil, bool, string, json.Number, []any and map[string]any. This file holds the
// spellings ADR-066 normalizes and maps the shared canonical form, which unlike the identity form has booleans,
// nulls and exact numbers, to result failure codes.

// Decimal and instant normalization applies only to these public property names.
var (
	decimalKeys = map[string]bool{"value": true, "amount": true, "actual": true, "expected": true,
		"absoluteDelta": true, "tolerance": true}
	timeKeys = map[string]bool{"earliestObservedAt": true, "latestObservedAt": true, "occurredAt": true,
		"openedAt": true, "closedAt": true}
	decimalText = regexp.MustCompile(`^([+-]?)(\d*)(?:\.(\d*))?(?:[eE]([+-]?\d{1,4}))?$`)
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
func Canonical(value any) ([]byte, error) {
	raw, err := canonicaljson.Marshal(value)
	if err != nil {
		return nil, canonicalFailure(err)
	}
	return raw, nil
}

// CanonicalHash is the lower-case SHA-256 of the canonical form.
func CanonicalHash(value any) (string, error) {
	sum, err := canonicaljson.Hash(value)
	if err != nil {
		return "", canonicalFailure(err)
	}
	return sum, nil
}

func canonicalFailure(err error) error {
	if errors.Is(err, canonicaljson.ErrNumber) {
		return resultError(CountMismatch)
	}
	return resultError(SchemaUnsupported)
}

// DecodeStored reads a stored staged value, keeping numbers exact.
func DecodeStored(text string) (any, error) {
	value, err := canonicaljson.Decode(text)
	if err != nil {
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
