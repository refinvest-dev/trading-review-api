package importcreate_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	analysis "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
)

// TR-ACC-ANALYSIS-051 on the period of analysisConfigJSON, 2025-01-01 to 2025-02-01.

// tradesOf replaces the times of the published units, so that only the given ones can fall in the period.
func (a analysisRig) tradesOf(t *testing.T, times ...[2]string) {
	t.Helper()
	a.ddl(t, `ALTER TABLE trading_ledger_review_units DISABLE TRIGGER USER`)
	a.exec(t, `UPDATE trading_ledger_review_units
SET unit_json=unit_json||'{"openedAt":"2020-01-01T00:00:00Z","closedAt":"2020-01-02T00:00:00Z"}'`)
	a.ddl(t, `DELETE FROM trading_ledger_review_units WHERE review_unit_id LIKE 'added-%'`)
	for i, at := range times {
		a.exec(t, `INSERT INTO trading_ledger_review_units(revision_id,review_unit_id,unit_json)
VALUES($1::uuid,$2,jsonb_build_object('openedAt',NULLIF($3,''),'closedAt',NULLIF($4,'')))`,
			a.revision, fmt.Sprintf("added-%d", i), at[0], at[1])
	}
}

// tradesWithin is n trades of the period.
func tradesWithin(n int) [][2]string {
	out := make([][2]string, n)
	for i := range out {
		out[i] = [2]string{"2025-01-10T00:00:00Z", "2025-01-11T00:00:00Z"}
	}
	return out
}

func TestAnalysisTradeLimitCountsWhatOpenedOrClosedInThePeriod(t *testing.T) {
	a := newAnalysisRig(t)
	strict := a.admissionWith(t, a.resultRig, a.runner, 1)
	inside := tradesWithin(1)[0]
	for name, tc := range map[string]struct {
		at      [2]string
		counted bool
	}{
		"both in it":               {inside, true},
		"opened at the start":      {[2]string{"2025-01-01T00:00:00Z", "2025-03-01T00:00:00Z"}, true},
		"opened just before it":    {[2]string{"2024-12-31T23:59:59.999999Z", "2025-03-01T00:00:00Z"}, false},
		"opened just before end":   {[2]string{"2025-01-31T23:59:59.999999Z", "2025-03-01T00:00:00Z"}, true},
		"opened at the end":        {[2]string{"2025-02-01T00:00:00Z", "2025-03-01T00:00:00Z"}, false},
		"closed at the start":      {[2]string{"2024-12-01T00:00:00Z", "2025-01-01T00:00:00Z"}, true},
		"closed just before it":    {[2]string{"2024-12-01T00:00:00Z", "2024-12-31T23:59:59.999999Z"}, false},
		"closed at the end":        {[2]string{"2024-12-01T00:00:00Z", "2025-02-01T00:00:00Z"}, false},
		"held through it":          {[2]string{"2024-12-01T00:00:00Z", "2025-03-01T00:00:00Z"}, false},
		"opened in it, still open": {[2]string{"2025-01-10T00:00:00Z", ""}, true},
		"still open from before":   {[2]string{"2024-12-01T00:00:00Z", ""}, false},
	} {
		t.Run(name, func(t *testing.T) {
			// One more trade than the limit of one is refused exactly when this one counts.
			a.tradesOf(t, inside, tc.at)
			cmd := a.command("counted")
			run, err := strict(a.ctx, cmd)
			if tc.counted {
				if want := (analysis.TooManyTrades{Count: 2, Limit: 1}); !errors.Is(err, want) || !reflect.DeepEqual(run, analysis.Run{}) {
					t.Fatalf("%+v, %v", run, err)
				}
				a.mustStore(t, 0, 0)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, table := range []string{"run_keys", "dispatches", "runs", "run_identities"} {
				a.exec(t, `DELETE FROM trading_analysis_`+table)
			}
		})
	}
}

func TestAnalysisTradeLimitAppliesOnlyToANewRun(t *testing.T) {
	a := newAnalysisRig(t)
	limited := func(maxTrades int64, key string) (analysis.Run, error) {
		return a.admissionWith(t, a.resultRig, a.runner, maxTrades)(a.ctx, a.command(key))
	}
	a.tradesOf(t, tradesWithin(3)...)
	// The units of another Revision are not of this one.
	a.ddl(t, `ALTER TABLE trading_ledger_review_units DROP CONSTRAINT trading_ledger_review_units_revision_id_fkey`)
	a.exec(t, `INSERT INTO trading_ledger_review_units SELECT gen_random_uuid(),review_unit_id,unit_json
FROM trading_ledger_review_units`)

	over := analysis.TooManyTrades{Count: 3, Limit: 2}
	if _, err := limited(2, "first"); !errors.Is(err, over) {
		t.Fatal(err)
	}
	a.mustStore(t, 0, 0)

	// The refused key is free, and as many trades as the limit are admitted.
	run, err := limited(3, "first")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"first", "second"} {
		if got, err := limited(2, key); err != nil || got.ID != run.ID {
			t.Fatal("the limit reached a Run that exists", key, got.ID, err)
		}
	}
	a.mustStore(t, 1, 2)

	// Another Run of a failed analysis is a new one, and the key of the failed one still answers.
	a.finish(t, run.ID, "FAILED")
	if _, err := limited(2, "third"); !errors.Is(err, over) {
		t.Fatal(err)
	}
	if got, err := limited(2, "first"); err != nil || got.ID != run.ID || got.Status != "FAILED" {
		t.Fatal(got, err)
	}
	a.mustStore(t, 1, 2)
}

func TestAnalysisTradeLimitIsToldOverHTTP(t *testing.T) {
	a := newAnalysisRig(t)
	a.tradesOf(t, tradesWithin(3)...)
	s := a.serveWith(t, 2)

	body := s.post(t, "key", analysisBody(analysisConfigJSON), 422, "ANALYSIS_TRADE_COUNT_EXCEEDED")
	if body["message"] != "분석 기간의 거래가 3건으로 한도 2건을 넘습니다. 기간을 줄여 다시 요청하세요." ||
		body["retryable"] != false || len(body) != 4 {
		t.Fatal(body)
	}
	s.mustStore(t, 0, 0)

	// The same key takes the shorter period.
	shorter := replaced(t, analysisConfigJSON, `"2025-02-01T00:00:00Z"`, `"2025-01-10T00:00:00Z"`)
	s.post(t, "key", analysisBody(string(shorter)), 202, "")
	s.mustStore(t, 1, 1)
}
