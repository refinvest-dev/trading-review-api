package strictjson_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/platform/strictjson"
)

func TestObjectRejectsRepairDuplicateAndFieldCoercion(t *testing.T) {
	for name, raw := range map[string]string{
		"duplicate": `{"x":1,"x":2}`, "escaped duplicate": `{"x":1,"\u0078":2}`,
		"case": `{"X":1}`, "unknown": `{"owner":1}`, "extra": `{"x":1}{}`,
		"high surrogate": `{"x":"\uD800"}`, "low surrogate": `{"x":"\uDC00"}`,
		"separated pair": `{"x":"\uD800 \uDC00"}`, "invalid UTF8": "{\"x\":\"\xff\"}",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := strictjson.Object([]byte(raw), "x"); !errors.Is(err, strictjson.ErrInvalid) {
				t.Fatal("malformed object accepted")
			}
		})
	}
}

func TestObjectPreservesValidUnicodeAndLiteralBackslashes(t *testing.T) {
	for _, raw := range []string{
		`{"x":"�"}`, `{"x":"\uFFFD"}`, `{"x":"\uD83D\uDE00"}`, `{"x":"😀"}`,
		`{"x":"\\uD800"}`, `{"x":"quoted \" text"}`, ` { "x" : "한글" } `,
	} {
		values, err := strictjson.Object([]byte(raw), "x")
		if err != nil || len(values) != 1 {
			t.Fatal("valid Unicode object rejected")
		}
		var value string
		if json.Unmarshal(values["x"], &value) != nil || value == "" {
			t.Fatal("value was lost")
		}
	}
}

func FuzzObject(f *testing.F) {
	for _, seed := range []string{`{"x":1}`, `{"x":"\uD800"}`, `{"x":"\uD83D\uDE00"}`, `{"x":1,"x":2}`} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 4096 {
			return
		}
		if result, err := strictjson.Object([]byte(input), "x"); err == nil {
			if !json.Valid([]byte(input)) || len(result) > 1 {
				t.Fatal("invalid JSON accepted")
			}
		}
	})
}
