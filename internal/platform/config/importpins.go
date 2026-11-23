package config

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"
)

// ImportPins is read only for an explicitly composed Import capability. Loading
// runtime Config does not load it or enable a route, job or pin installation.
type ImportPins struct {
	ArtifactDirectory     string
	ApprovalFile          string
	ExpectedReleaseSHA256 string
	PrepareTimeout        time.Duration
}

// LogValue omits paths, release identity and the complete configuration.
func (c ImportPins) LogValue() slog.Value {
	return slog.StringValue("import_pins")
}

// LoadImportPins requires all four inputs, with no inferred/default approval.
// It validates syntax only; the installer owns protected file access and trust.
func LoadImportPins(lookup func(string) (string, bool)) (ImportPins, error) {
	if lookup == nil {
		return ImportPins{}, fmt.Errorf("environment lookup required")
	}

	var c ImportPins
	for _, item := range []struct {
		key    string
		target *string
	}{
		{"TRADING_REVIEW_IMPORT_PIN_DIRECTORY", &c.ArtifactDirectory},
		{"TRADING_REVIEW_IMPORT_PIN_APPROVAL_FILE", &c.ApprovalFile},
		{"TRADING_REVIEW_IMPORT_PIN_EXPECTED_RELEASE_SHA256", &c.ExpectedReleaseSHA256},
	} {
		value, present := lookup(item.key)
		if !present || strings.TrimSpace(value) == "" {
			return ImportPins{}, fmt.Errorf("missing %s", item.key)
		}
		*item.target = strings.TrimSpace(value)
	}

	const key = "TRADING_REVIEW_IMPORT_PIN_PREPARE_TIMEOUT"
	raw, present := lookup(key)
	if !present || strings.TrimSpace(raw) == "" {
		return ImportPins{}, fmt.Errorf("missing %s", key)
	}
	var err error
	c.PrepareTimeout, err = time.ParseDuration(strings.TrimSpace(raw))
	if err != nil {
		return ImportPins{}, fmt.Errorf("invalid %s", key)
	}
	if err := c.Validate(); err != nil {
		return ImportPins{}, err
	}

	return c, nil
}

// LoadImportPinsWithDotEnv overlays one optional file below process inputs.
func LoadImportPinsWithDotEnv(path string, lookup func(string) (string, bool)) (ImportPins, error) {
	settings, err := ReadSettings(path, lookup)
	if err != nil {
		return ImportPins{}, err
	}
	return settings.ImportPins()
}

func (c ImportPins) Validate() error {
	for _, item := range []struct{ key, path string }{
		{"TRADING_REVIEW_IMPORT_PIN_DIRECTORY", c.ArtifactDirectory},
		{"TRADING_REVIEW_IMPORT_PIN_APPROVAL_FILE", c.ApprovalFile},
	} {
		if !normalizedLocalPath(item.path) {
			return fmt.Errorf("invalid %s", item.key)
		}
	}
	if len(c.ExpectedReleaseSHA256) != 64 || strings.IndexFunc(c.ExpectedReleaseSHA256, func(c rune) bool {
		return !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f')
	}) >= 0 {
		return fmt.Errorf("invalid TRADING_REVIEW_IMPORT_PIN_EXPECTED_RELEASE_SHA256")
	}
	if c.PrepareTimeout <= 0 {
		return fmt.Errorf("invalid TRADING_REVIEW_IMPORT_PIN_PREPARE_TIMEOUT")
	}
	return nil
}

func normalizedLocalPath(path string) bool {
	return path != "" && filepath.IsAbs(path) && path == filepath.Clean(path) &&
		path == strings.TrimSpace(path) && !strings.ContainsRune(path, 0) &&
		!strings.HasPrefix(path, `\\`) && !strings.HasPrefix(path, "//")
}
