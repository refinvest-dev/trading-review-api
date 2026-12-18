package normalization

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestClassifyJobFailure(t *testing.T) {
	for code, want := range map[string]JobFailureKind{
		"ARTIFACT_REFERENCE_EXPIRED": JobRetryable, "GRANT_REFRESH_DEADLINE_EXCEEDED": JobRetryable,
		"TEMPORARY_DEPENDENCY_FAILURE": JobRetryable, "FILE_FORMAT_INVALID": JobSourceRejected,
		"RECORD_CONFLICT": JobSourceRejected, "SOURCE_ARTIFACT_EXPIRED": JobOperational,
		"RESULT_HASH_MISMATCH": JobOperational, "": JobUnknown, "NEW_CODE": JobUnknown,
	} {
		if got := ClassifyJobFailure(code); got != want {
			t.Errorf("%q = %v, want %v", code, got, want)
		}
	}
}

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
