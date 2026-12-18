package normalization

import (
	"testing"
)

func canonicalOf(t *testing.T, stored string) (string, error) {
	t.Helper()
	value, err := DecodeStored(stored)
	if err != nil {
		t.Fatal(err)
	}
	normalized, err := Normalize(value)
	if err != nil {
		return "", err
	}
	raw, err := Canonical(normalized)
	return string(raw), err
}

func TestResultCanonicalForm(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		// U+1F600 is a surrogate pair and sorts before U+FF21 in UTF-16.
		"key order":       {`{"Ａ":1,"😀":2,"a":3}`, `{"a":3,"😀":2,"Ａ":1}`},
		"decimal":         {`{"amount":"-00.000","value":"1.2300"}`, `{"amount":"0","value":"1.23"}`},
		"instant":         {`{"occurredAt":"2026-01-02T12:04:05.120+09:00"}`, `{"occurredAt":"2026-01-02T03:04:05.12Z"}`},
		"untouched names": {`{"allowlistedFields":{"value":"1.500"},"note":"1.500"}`, `{"allowlistedFields":{"value":"1.500"},"note":"1.500"}`},
		"array order":     {`[3,1,2]`, `[3,1,2]`},
	} {
		got, err := canonicalOf(t, tc.in)
		if err != nil || got != tc.want {
			t.Errorf("%s = %s, %v; want %s", name, got, err, tc.want)
		}
	}
	for _, refused := range []string{`{"n":1.5}`, `{"n":-1}`, `{"n":1e3}`, `{"n":9007199254740992}`} {
		if got, err := canonicalOf(t, refused); err == nil {
			t.Errorf("%s was accepted as %s", refused, got)
		}
	}
}

func TestResultSortKeyFollowsUTF16(t *testing.T) {
	if !(SortKey("a") < SortKey("ab") && SortKey("ab") < SortKey("😀") && SortKey("😀") < SortKey("Ａ")) {
		t.Fatal("sort keys do not order by UTF-16 code units")
	}
}
