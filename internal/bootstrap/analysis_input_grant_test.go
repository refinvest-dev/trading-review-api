package bootstrap

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"testing"
	"time"
)

func analysisGrantSettingsValues(t *testing.T) map[string]any {
	t.Helper()
	root := t.TempDir()

	return map[string]any{
		"root": root, "keyFile": filepath.Join(root, "key"), "keyVersion": "input-v1",
		"secretFile": filepath.Join(root, "secret"), "baseURL": "https://trading-review.test",
		"maxConcurrent": 2, "downloadTimeout": "1m",
	}
}

func TestAnalysisInputGrantSettingsAreClosedAndBounded(t *testing.T) {
	valid := analysisGrantSettingsValues(t)
	decode := func(values map[string]any) error {
		raw, err := json.Marshal(values)
		if err != nil {
			t.Fatal(err)
		}
		_, err = decodeAnalysisInputGrantRuntime(raw)
		return err
	}
	if err := decode(valid); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]struct {
		field string
		value any
	}{
		"unknown field":        {"storageId", "store-1"},
		"null":                 {"secretFile", nil},
		"relative root":        {"root", "data"},
		"relative secret":      {"secretFile", "secret"},
		"no key version":       {"keyVersion", ""},
		"no concurrency":       {"maxConcurrent", 0},
		"too much concurrency": {"maxConcurrent", 65},
		"unbounded":            {"downloadTimeout", "1h"},
	} {
		values := maps.Clone(valid)
		values[change.field] = change.value
		if decode(values) == nil {
			t.Error("accepted", name)
		}
	}
}

// The route is off unless the trust file turns it on with its own settings, and it starts no API by itself.
func TestAnalysisInputGrantRouteIsOffByDefault(t *testing.T) {
	material := ownerMaterial(t)
	decode := func(change func(map[string]any)) (ownerRuntime, error) {
		values := maps.Clone(material)
		change(values)
		raw, err := json.Marshal(values)
		if err != nil {
			t.Fatal(err)
		}
		return decodeOwnerRuntime(raw, 10*time.Second)
	}
	settings := analysisGrantSettingsValues(t)

	plain, err := decode(func(map[string]any) {})
	if err != nil || plain.analysisGrantsEnabled {
		t.Fatal("default", plain.analysisGrantsEnabled, err)
	}
	enabled, err := decode(func(v map[string]any) {
		v["analysisInputGrantsEnabled"] = true
		v["analysisInputGrantSettings"] = settings
	})
	if err != nil || !enabled.analysisGrantsEnabled || enabled.artifactGrantsEnabled ||
		enabled.analysisGrants.MaxConcurrent != 2 {
		t.Fatal("enabled", err)
	}
	for name, change := range map[string]func(map[string]any){
		"flag without settings": func(v map[string]any) { v["analysisInputGrantsEnabled"] = true },
		"settings without flag": func(v map[string]any) { v["analysisInputGrantSettings"] = settings },
		"no other route": func(v map[string]any) {
			v["metadataEnabled"] = false
			v["analysisInputGrantsEnabled"] = true
			v["analysisInputGrantSettings"] = settings
		},
	} {
		if _, err := decode(change); err == nil {
			t.Error("accepted", name)
		}
	}
}
