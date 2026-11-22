package config

import (
	"bytes"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func pinValues(t *testing.T) map[string]string {
	t.Helper()
	root := t.TempDir()
	return map[string]string{
		"TRADING_REVIEW_IMPORT_PIN_DIRECTORY":               filepath.Join(root, "private-artifacts"),
		"TRADING_REVIEW_IMPORT_PIN_APPROVAL_FILE":           filepath.Join(root, "private-approval.json"),
		"TRADING_REVIEW_IMPORT_PIN_EXPECTED_RELEASE_SHA256": strings.Repeat("a", 64),
		"TRADING_REVIEW_IMPORT_PIN_PREPARE_TIMEOUT":         "2s",
	}
}

func TestImportPinsRequireExplicitLoadingAndPerformNoFileIO(t *testing.T) {
	input := pinValues(t) // Neither the artifact directory nor approval file exists.
	pins, err := LoadImportPins(values(input))
	if err != nil || pins.PrepareTimeout != 2*time.Second || pins.ArtifactDirectory != input["TRADING_REVIEW_IMPORT_PIN_DIRECTORY"] {
		t.Fatal("syntactic configuration attempted installation", err)
	}

	// Health-only roles do not consume pin inputs, even if they are incomplete
	// or malformed. These values never implicitly enable an Import capability.
	input["TRADING_REVIEW_DATABASE_URL"] = "runtime-db-placeholder"
	input["TRADING_REVIEW_IMPORT_PIN_DIRECTORY"] = "private-invalid-relative-path"
	delete(input, "TRADING_REVIEW_IMPORT_PIN_APPROVAL_FILE")
	for _, role := range []string{API, Worker} {
		if _, err := Load(role, values(input)); err != nil {
			t.Fatal("unused pin config became a role requirement", err)
		}
	}
}

func TestImportPinsRejectEveryMissingOrExplicitEmptyInput(t *testing.T) {
	for key := range pinValues(t) {
		for _, kind := range []string{"absent", "empty", "blank"} {
			t.Run(key+"/"+kind, func(t *testing.T) {
				input := pinValues(t)
				switch kind {
				case "absent":
					delete(input, key)
				case "empty":
					input[key] = ""
				case "blank":
					input[key] = " \t "
				}

				pins, err := LoadImportPins(values(input))
				if pins != (ImportPins{}) || err == nil || !strings.Contains(err.Error(), key) {
					t.Fatal("missing input received a fallback or partial config")
				}
			})
		}
	}
	if _, err := LoadImportPins(nil); err == nil {
		t.Fatal("nil environment lookup accepted")
	}
}

func TestImportPinValidationDoesNotExposeInvalidValues(t *testing.T) {
	for _, tc := range []struct{ name, key, value string }{
		{"relative-directory", "DIRECTORY", "private-relative-path"},
		{"relative-approval", "APPROVAL_FILE", "private-approval.json"},
		{"unc", "DIRECTORY", `\\private-host\private-share`},
		{"device", "DIRECTORY", `\\?\C:\private-path`},
		{"network-posix", "DIRECTORY", "//private-host/private-path"},
		{"nul", "APPROVAL_FILE", filepath.Join(t.TempDir(), "private\x00path")},
		{"traversal", "DIRECTORY", t.TempDir() + string(filepath.Separator) + "private" + string(filepath.Separator) + ".."},
		{"upper-digest", "EXPECTED_RELEASE_SHA256", strings.Repeat("A", 64)},
		{"short-digest", "EXPECTED_RELEASE_SHA256", "private-digest"},
		{"bad-digest", "EXPECTED_RELEASE_SHA256", strings.Repeat("g", 64)},
		{"zero-timeout", "PREPARE_TIMEOUT", "0s"},
		{"negative-timeout", "PREPARE_TIMEOUT", "-1s"},
		{"overflow-timeout", "PREPARE_TIMEOUT", "999999999999999999999h"},
		{"bad-timeout", "PREPARE_TIMEOUT", "private-duration"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := pinValues(t)
			key := "TRADING_REVIEW_IMPORT_PIN_" + tc.key
			input[key] = tc.value
			pins, err := LoadImportPins(values(input))
			if pins != (ImportPins{}) || err == nil || !strings.Contains(err.Error(), key) || strings.Contains(err.Error(), tc.value) {
				t.Fatal("unsafe pin validation result")
			}
		})
	}
}

func TestImportPinDotEnvPreservesProcessOverridesIncludingEmpty(t *testing.T) {
	input := pinValues(t)
	var content strings.Builder
	for key, value := range input {
		fmt.Fprintf(&content, "%s=%q\n", key, value)
	}
	path := envFile(t, content.String())
	pins, err := LoadImportPinsWithDotEnv(path, values(map[string]string{
		"TRADING_REVIEW_IMPORT_PIN_PREPARE_TIMEOUT": "3s",
	}))
	if err != nil || pins.PrepareTimeout != 3*time.Second || pins.ExpectedReleaseSHA256 != input["TRADING_REVIEW_IMPORT_PIN_EXPECTED_RELEASE_SHA256"] {
		t.Fatal("process/file precedence changed", err)
	}

	for key := range input {
		if _, err := LoadImportPinsWithDotEnv(path, values(map[string]string{key: ""})); err == nil {
			t.Fatal("explicit empty process value used file fallback")
		}
	}
	if _, err := LoadImportPinsWithDotEnv(filepath.Join(t.TempDir(), "missing.env"), values(input)); err != nil {
		t.Fatal("optional missing dotenv prevented explicit process settings", err)
	}
	if _, err := LoadImportPinsWithDotEnv(envFile(t, "KEY='private-malformed"), values(input)); err == nil || strings.Contains(err.Error(), "private-malformed") {
		t.Fatal("process settings hid or exposed a malformed dotenv")
	}
	if _, err := LoadImportPinsWithDotEnv(path, nil); err == nil {
		t.Fatal("nil process lookup accepted")
	}
}

func TestImportPinLoggingOmitsDeploymentInputs(t *testing.T) {
	input := pinValues(t)
	pins, err := LoadImportPins(values(input))
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	slog.New(slog.NewJSONHandler(&output, nil)).Info("configured", "pins", pins)
	for _, value := range input {
		if strings.Contains(output.String(), value) {
			t.Fatal("pin config logging exposed deployment input")
		}
	}
}
