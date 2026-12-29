package bootstrap

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func validateSettings() map[string]any {
	return map[string]any{
		"producerArtifactSha256": strings.Repeat("a", 64), "readerArtifactSha256": strings.Repeat("b", 64),
		"computeArtifactSha256": strings.Repeat("c", 64),
		"retryPolicyVersion":    "TRADING_NORMALIZATION_RETRY_V1", "maxAttempts": 5, "maxElapsedSeconds": 1800,
		"initialDelaySeconds": 2, "maxDelaySeconds": 60, "jitter": "FULL_JITTER", "maxAcceptedPayloadBytes": 52428800,
		"resultVersionPin": map[string]any{"resultSchemaVersion": "TRADING_NORMALIZATION_RESULT_V1",
			"resultHashSpecificationVersion": "TRADING_NORMALIZATION_RESULT_HASH_V1"},
	}
}

func resultPinOf(material map[string]any) map[string]any {
	return material["importValidateSettings"].(map[string]any)["resultVersionPin"].(map[string]any)
}

func validateMaterial(t *testing.T) map[string]any {
	t.Helper()
	material := ownerMaterial(t)
	material["metadataEnabled"], material["importValidateEnabled"] = false, true
	material["importValidateSettings"] = validateSettings()
	caller := material["callers"].([]any)[0].(map[string]any)
	caller["readAllowed"], caller["validateImportAllowed"] = false, true
	return material
}

func decodeValidateMaterial(t *testing.T, material map[string]any) (ownerRuntime, error) {
	t.Helper()
	raw, err := json.Marshal(material)
	if err != nil {
		t.Fatal(err)
	}
	return decodeOwnerRuntime(raw, 10*time.Second)
}

func TestOwnerRuntimeSelectsImportValidationWithItsOwnSettingsAndCallerPermission(t *testing.T) {
	selected, err := decodeValidateMaterial(t, validateMaterial(t))
	if err != nil {
		t.Fatal(err)
	}
	if selected.metadataEnabled || !selected.importValidateEnabled || selected.allocatesID() || selected.importCreateEnabled ||
		selected.importUploadEnabled || selected.artifactDeleteEnabled {
		t.Fatalf("validation selector widened another operation: %+v", selected)
	}
	settings := selected.importValidate
	if settings.maxAttempts != 5 || settings.maxElapsed != 30*time.Minute || settings.initialDelay != 2*time.Second ||
		settings.maxDelay != time.Minute || settings.jitter != "FULL_JITTER" || settings.maxAcceptedPayloadBytes != 52428800 ||
		settings.retryPolicyVersion != "TRADING_NORMALIZATION_RETRY_V1" ||
		settings.resultSchemaVersion != "TRADING_NORMALIZATION_RESULT_V1" ||
		settings.resultHashSpecification != "TRADING_NORMALIZATION_RESULT_HASH_V1" {
		t.Fatalf("policy values changed while decoding: %+v", settings)
	}
	permission := selected.admission.Callers[0]
	if !permission.ValidateImportAllowed || permission.CreateImportAllowed || permission.UploadArtifactAllowed ||
		permission.GetImportSessionAllowed || permission.DeleteArtifactAllowed || permission.ReadAllowed {
		t.Fatal("the validation permission must not open another operation")
	}
}

func TestOwnerRuntimeImportValidationFailsClosed(t *testing.T) {
	for name, change := range map[string]func(map[string]any){
		"unsupported caller": func(m map[string]any) { m["callers"].([]any)[0].(map[string]any)["id"] = "gateway" },
		"permission without selector": func(m map[string]any) {
			m["metadataEnabled"], m["importValidateEnabled"] = true, false
			delete(m, "importValidateSettings")
		},
		"selector without settings": func(m map[string]any) { delete(m, "importValidateSettings") },
		"settings without selector": func(m map[string]any) { m["metadataEnabled"], m["importValidateEnabled"] = true, false },
		"another operation's settings do not stand in": func(m map[string]any) {
			delete(m, "importValidateSettings")
			m["importCreateSettings"] = map[string]any{}
		},
		"missing policy value": func(m map[string]any) { delete(m["importValidateSettings"].(map[string]any), "maxAttempts") },
		"unknown settings key": func(m map[string]any) { m["importValidateSettings"].(map[string]any)["retryEnabled"] = true },
		"null policy value":    func(m map[string]any) { m["importValidateSettings"].(map[string]any)["jitter"] = nil },
		"short build digest":   func(m map[string]any) { m["importValidateSettings"].(map[string]any)["producerArtifactSha256"] = "abc" },
		"upper-case digest": func(m map[string]any) {
			m["importValidateSettings"].(map[string]any)["readerArtifactSha256"] = strings.Repeat("A", 64)
		},
		"zero elapsed":       func(m map[string]any) { m["importValidateSettings"].(map[string]any)["maxElapsedSeconds"] = 0 },
		"zero initial delay": func(m map[string]any) { m["importValidateSettings"].(map[string]any)["initialDelaySeconds"] = 0 },
		"delay order":        func(m map[string]any) { m["importValidateSettings"].(map[string]any)["initialDelaySeconds"] = 61 },
		"fractional seconds": func(m map[string]any) { m["importValidateSettings"].(map[string]any)["maxDelaySeconds"] = 1.5 },
		"attempts as string": func(m map[string]any) { m["importValidateSettings"].(map[string]any)["maxAttempts"] = "5" },
		"payload as string":  func(m map[string]any) { m["importValidateSettings"].(map[string]any)["maxAcceptedPayloadBytes"] = "1" },
		"elapsed over a day": func(m map[string]any) { m["importValidateSettings"].(map[string]any)["maxElapsedSeconds"] = 86401 },
		"retry version type": func(m map[string]any) { m["importValidateSettings"].(map[string]any)["retryPolicyVersion"] = 7 },
		"missing result pin": func(m map[string]any) { delete(m["importValidateSettings"].(map[string]any), "resultVersionPin") },
		"null result pin":    func(m map[string]any) { m["importValidateSettings"].(map[string]any)["resultVersionPin"] = nil },
		"result pin as string": func(m map[string]any) {
			m["importValidateSettings"].(map[string]any)["resultVersionPin"] = "TRADING_NORMALIZATION_RESULT_V1"
		},
		"result pin without hash": func(m map[string]any) { delete(resultPinOf(m), "resultHashSpecificationVersion") },
		"unknown result pin key":  func(m map[string]any) { resultPinOf(m)["resultVersion"] = "V2" },
		"null result schema":      func(m map[string]any) { resultPinOf(m)["resultSchemaVersion"] = nil },
		"result schema type":      func(m map[string]any) { resultPinOf(m)["resultSchemaVersion"] = 2 },
	} {
		t.Run(name, func(t *testing.T) {
			material := validateMaterial(t)
			change(material)
			if _, err := decodeValidateMaterial(t, material); err == nil {
				t.Fatal("an invalid validation configuration was accepted")
			}
		})
	}
}

// ADR-110 opens a retry apart from validation, and only while validation is open.
func TestOwnerRuntimeSelectsImportRetryOnlyBesideValidation(t *testing.T) {
	retrying := func() (material, caller map[string]any) {
		material = validateMaterial(t)
		material["importRetryEnabled"] = true
		caller = material["callers"].([]any)[0].(map[string]any)
		caller["retryImportAllowed"] = true
		return material, caller
	}

	material, _ := retrying()
	selected, err := decodeValidateMaterial(t, material)
	if err != nil || !selected.importRetryEnabled || selected.allocatesID() || !selected.admission.Callers[0].RetryImportAllowed {
		t.Fatalf("%+v %v", selected, err)
	}
	selected, err = decodeValidateMaterial(t, validateMaterial(t))
	if err != nil || selected.importRetryEnabled || selected.admission.Callers[0].RetryImportAllowed {
		t.Fatalf("validation opened a retry: %+v %v", selected, err)
	}

	for name, change := range map[string]func(material, caller map[string]any){
		"without validation": func(m, c map[string]any) {
			m["metadataEnabled"], m["importValidateEnabled"] = true, false
			delete(m, "importValidateSettings")
			c["readAllowed"], c["validateImportAllowed"] = true, false
		},
		"permission without selector": func(m, _ map[string]any) { m["importRetryEnabled"] = false },
		"unsupported caller":          func(_, c map[string]any) { c["id"], c["validateImportAllowed"] = "gateway", false },
		"selector as string":          func(m, _ map[string]any) { m["importRetryEnabled"] = "true" },
		"own settings":                func(m, _ map[string]any) { m["importRetrySettings"] = validateSettings() },
	} {
		t.Run(name, func(t *testing.T) {
			material, caller := retrying()
			change(material, caller)
			if _, err := decodeValidateMaterial(t, material); err == nil {
				t.Fatal("an invalid retry configuration was accepted")
			}
		})
	}
}

func TestOwnerRuntimeValidationNeedsNoSnowflakeNode(t *testing.T) {
	material := validateMaterial(t)
	material["snowflakeNode"], material["snowflakeTimeout"] = 25, "1s"
	if _, err := decodeValidateMaterial(t, material); err == nil {
		t.Fatal("a Snowflake node was accepted for an operation that allocates no ID")
	}
}
