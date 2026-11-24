package owneradmission_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strings"
)

// Fixture-side decoding only echoes already-verified input; it grants no real Core authority.
func splitClaims(token string) map[string]json.RawMessage {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil
	}
	var values map[string]json.RawMessage
	if json.NewDecoder(bytes.NewReader(raw)).Decode(&values) != nil {
		return nil
	}
	return values
}
