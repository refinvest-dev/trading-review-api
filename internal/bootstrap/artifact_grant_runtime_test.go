package bootstrap

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"testing"
)

func TestArtifactGrantSettingsAreClosedAndBounded(t *testing.T) {
	root := t.TempDir()
	valid := map[string]any{
		"root": root, "storageId": "store-1", "keyFile": filepath.Join(root, "key"), "keyVersion": "k1",
		"secretFile": filepath.Join(root, "secret"), "baseURL": "https://trading-review.test",
		"maxConcurrent": 2, "downloadTimeout": "1m",
	}
	decode := func(values map[string]any) error {
		raw, err := json.Marshal(values)
		if err != nil {
			t.Fatal(err)
		}
		_, err = decodeArtifactGrantRuntime(raw)
		return err
	}
	if err := decode(valid); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]struct {
		field string
		value any
	}{
		"unknown field":  {"extra", "x"},
		"null":           {"secretFile", nil},
		"relative root":  {"root", "data"},
		"no concurrency": {"maxConcurrent", 0},
		"unbounded":      {"downloadTimeout", "1h"},
	} {
		values := maps.Clone(valid)
		values[change.field] = change.value
		if decode(values) == nil {
			t.Error("accepted", name)
		}
	}
}
