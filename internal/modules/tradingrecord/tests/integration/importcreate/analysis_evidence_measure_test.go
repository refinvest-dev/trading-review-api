package importcreate_test

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

// ARQ-A08 of the evidence: a page is bounded by its size, and what may grow are the allocations of its unit. The
// Metrics give the unit every membership, among those of many others. It is skipped unless:
//
//	TRADING_REVIEW_MEASURE_ANALYSIS_EVIDENCE=1000,10000   (allocations of the unit)
func TestAnalysisUnitEvidenceMeasurement(t *testing.T) {
	text := os.Getenv("TRADING_REVIEW_MEASURE_ANALYSIS_EVIDENCE")
	if text == "" {
		t.Skip("set TRADING_REVIEW_MEASURE_ANALYSIS_EVIDENCE=1000,10000 for the local measurement of the evidence")
	}
	for _, part := range strings.Split(text, ",") {
		count, err := strconv.Atoi(part)
		if err != nil || count < 100 {
			t.Fatal("TRADING_REVIEW_MEASURE_ANALYSIS_EVIDENCE takes allocations of at least 100, got", part)
		}
		t.Run(part, func(t *testing.T) {
			s, runID := evidenceRig(t)
			s.manyUnits(t, runID, 10000, 2)
			s.storeEvidence(t, "unit-10", count)
			s.ddl(t, `ANALYZE`)
			s.measureReads(t, runID, oneUnit("unit-10"), evidenceOf("unit-10", ""), evidenceOf("unit-10", "?size=100"),
				evidenceOf("unit-10", fmt.Sprintf("?size=100&page=%d", (count-1)/100)))
		})
	}
}
