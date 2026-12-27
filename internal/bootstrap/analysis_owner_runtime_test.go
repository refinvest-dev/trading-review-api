package bootstrap

import (
	"reflect"
	"slices"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
)

// analysisReadPermissions are the operations of analysisReadEnabled, by the caller field that opens each.
var analysisReadPermissions = map[string]string{
	"getAnalysisRunAllowed":    "GetAnalysisRunAllowed",
	"listAnalysisRunsAllowed":  "ListAnalysisRunsAllowed",
	"getAnalysisReviewAllowed": "GetAnalysisReviewAllowed",
	"getAnalysisMetricAllowed": "GetAnalysisMetricAllowed",
	"listAnalysisUnitsAllowed": "ListAnalysisUnitsAllowed",
	"getAnalysisUnitAllowed":   "GetAnalysisUnitAllowed",
	"listAnalysisPairsAllowed": "ListAnalysisPairsAllowed",

	"getAnalysisUnitEvidenceAllowed": "GetAnalysisUnitEvidenceAllowed",
}

// analysisSettings turns on only the analysis operations.
func analysisSettings(t *testing.T, admission bool) ownerSettings {
	t.Helper()
	s := newOwnerSettings(t)
	s.file["metadataEnabled"], s.caller["readAllowed"] = false, false
	s.file["analysisReadEnabled"] = true
	if admission {
		s.file["analysisAdmissionEnabled"] = true
		s.allocateID(25, "1s")
	}

	return s
}

func grantedPermissions(caller tradingrecord.OwnerQueryCaller) []string {
	var granted []string
	value := reflect.ValueOf(caller)
	for i := range value.NumField() {
		if field := value.Field(i); field.Kind() == reflect.Bool && field.Bool() {
			granted = append(granted, value.Type().Field(i).Name)
		}
	}

	return granted
}

func TestAnalysisOperationsAreOffByDefault(t *testing.T) {
	plain := newOwnerSettings(t).mustAccept(t)
	if plain.analysisReadEnabled || plain.analysisAdmitEnabled {
		t.Fatal("an analysis operation is on without its setting")
	}

	off := newOwnerSettings(t)
	off.file["analysisReadEnabled"], off.file["analysisAdmissionEnabled"] = false, false
	if got := off.mustAccept(t); got.analysisReadEnabled || got.analysisAdmitEnabled {
		t.Fatal("an analysis operation is on while its setting is false")
	}
}

func TestAnalysisReadsNeedNoIDAndNoAdmission(t *testing.T) {
	reads := analysisSettings(t, false).mustAccept(t)
	if !reads.analysisReadEnabled || reads.analysisAdmitEnabled || reads.allocatesID() || !reads.hasRoute() {
		t.Fatal("the reads selected something else")
	}

	allocating := analysisSettings(t, false)
	allocating.allocateID(25, "1s")
	allocating.mustRefuse(t)
}

func TestAnalysisAdmissionNeedsTheReadsAndAnID(t *testing.T) {
	both := analysisSettings(t, true).mustAccept(t)
	if !both.analysisReadEnabled || !both.analysisAdmitEnabled || !both.allocatesID() {
		t.Fatal("admission is not on")
	}

	for name, change := range map[string]func(ownerSettings){
		"reads not set":   func(s ownerSettings) { delete(s.file, "analysisReadEnabled") },
		"reads off":       func(s ownerSettings) { s.file["analysisReadEnabled"] = false },
		"another route":   func(s ownerSettings) { delete(s.file, "analysisReadEnabled"); s.file["metadataEnabled"] = true },
		"no node":         func(s ownerSettings) { delete(s.file, "snowflakeNode") },
		"no node timeout": func(s ownerSettings) { delete(s.file, "snowflakeTimeout") },
		"null":            func(s ownerSettings) { s.file["analysisAdmissionEnabled"] = nil },
		"text":            func(s ownerSettings) { s.file["analysisAdmissionEnabled"] = "true" },
		"null reads":      func(s ownerSettings) { s.file["analysisReadEnabled"] = nil },
	} {
		t.Run(name, func(t *testing.T) {
			s := analysisSettings(t, true)
			change(s)
			s.mustRefuse(t)
		})
	}
}

// Each permission opens one operation, belongs to core-api, and needs the setting of that operation.
func TestAnalysisPermissionsOpenOneOperationEach(t *testing.T) {
	permissions := map[string]string{"admitAnalysisAllowed": "AdmitAnalysisAllowed"}
	for name, field := range analysisReadPermissions {
		permissions[name] = field
	}
	for name, field := range permissions {
		t.Run(name, func(t *testing.T) {
			admission := name == "admitAnalysisAllowed"
			s := analysisSettings(t, admission)
			s.caller[name] = true
			if got := grantedPermissions(s.mustAccept(t).admission.Callers[0]); !slices.Equal(got, []string{field}) {
				t.Fatalf("granted %v, want %s", got, field)
			}

			s.caller["id"] = "gateway"
			s.mustRefuse(t)

			off := newOwnerSettings(t)
			if admission {
				off = analysisSettings(t, false)
			}
			off.caller[name] = true
			off.mustRefuse(t)
		})
	}
}
