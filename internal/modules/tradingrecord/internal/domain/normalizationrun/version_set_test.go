package normalizationrun

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestVersionSetMatchesByValue(t *testing.T) {
	hash := strings.Repeat("a", 64)
	identity := `{"hashSpecificationVersion":"SPEC","targetVersionSet":{"versionSetHash":"` + hash + `","normalizer":{"a":"1","b":"2"}}}`
	versions, err := ReadVersionSet(identity)
	if err != nil || versions.Hash != hash {
		t.Fatal(versions, err)
	}
	reordered := json.RawMessage(`{ "normalizer": {"b":"2","a":"1"}, "versionSetHash":"` + hash + `"}`)
	if !versions.Matches("SPEC", reordered) {
		t.Fatal("key order changed the result")
	}
	for name, target := range map[string]json.RawMessage{
		"changed": json.RawMessage(`{"versionSetHash":"` + hash + `","normalizer":{"a":"1","b":"3"}}`),
		"missing": json.RawMessage(`{"versionSetHash":"` + hash + `"}`),
		"empty":   nil,
	} {
		if versions.Matches("SPEC", target) {
			t.Error(name)
		}
	}
	if versions.Matches("OTHER", reordered) {
		t.Error("another hash specification matched")
	}
	if _, err := ReadVersionSet(`{"hashSpecificationVersion":"SPEC","targetVersionSet":{}}`); err == nil {
		t.Error("a version set without its hash was read")
	}
}
