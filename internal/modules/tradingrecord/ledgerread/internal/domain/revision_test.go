package domain

import (
	"slices"
	"testing"
	"time"
)

func at(second int64) time.Time { return time.Unix(second, 0).UTC() }

func TestObservedPeriodCoversBothFiles(t *testing.T) {
	for name, tc := range map[string]struct {
		files      []Observation
		start, end int64
		ok         bool
	}{
		"one inside the other":  {[]Observation{{at(10), at(90)}, {at(20), at(30)}}, 10, 91, true},
		"apart":                 {[]Observation{{at(50), at(60)}, {at(10), at(20)}}, 10, 61, true},
		"one second":            {[]Observation{{at(10), at(10)}}, 10, 11, true},
		"one file without rows": {[]Observation{{}, {at(10), at(20)}}, 10, 21, true},
		"no observed row":       {[]Observation{{}, {}}, 0, 0, false},
		"no file":               {nil, 0, 0, false},
		"backwards":             {[]Observation{{at(10), at(9)}}, 0, 0, false},
		"only an end":           {[]Observation{{Latest: at(9)}}, 0, 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := ObservedPeriod(tc.files)
			if ok != tc.ok || ok && (!got.Start.Equal(at(tc.start)) || !got.End.Equal(at(tc.end))) {
				t.Fatal(got, ok)
			}
		})
	}
}

func TestCompletenessTakesTheFirstMatchingRule(t *testing.T) {
	for _, tc := range []struct {
		statuses []string
		want     Completeness
	}{
		{nil, Indeterminate},
		{[]string{"COMPLETE"}, Complete},
		{[]string{"COMPLETE", "LEFT_CENSORED"}, LeftCensored},
		{[]string{"RIGHT_CENSORED", "COMPLETE"}, RightCensored},
		{[]string{"RIGHT_CENSORED", "LEFT_CENSORED"}, BothCensored},
		{[]string{"LEFT_CENSORED", "RIGHT_CENSORED", "UNSUPPORTED"}, Indeterminate},
		{[]string{"INCONSISTENT", "COMPLETE"}, Indeterminate},
	} {
		if got, ok := CompletenessOf(tc.statuses); !ok || got != tc.want {
			t.Errorf("%v = %s %v, want %s", tc.statuses, got, ok, tc.want)
		}
	}
	for _, unknown := range [][]string{{"BOTH_CENSORED"}, {"INCONSISTENT", ""}} {
		if got, ok := CompletenessOf(unknown); ok {
			t.Errorf("%v was decided as %s", unknown, got)
		}
	}
}

func TestReferencedTermsAreThoseOfTheRecordsInOrder(t *testing.T) {
	term := func(id string) Term { return Term{id, "S" + id, "USDT", "1", "v1"} }
	pinned := []Term{term("b"), term("a"), term("B"), {InstrumentID: "broken"}}
	got, ok := ReferencedTerms([]string{"b", "a", "B"}, pinned)
	if !ok || !slices.Equal(got, []Term{term("B"), term("a"), term("b")}) {
		t.Fatal(got, ok)
	}
	if got, ok := ReferencedTerms(nil, pinned); !ok || len(got) != 0 {
		t.Fatal("a Revision without records names no instrument", got, ok)
	}
	for name, tc := range map[string]struct {
		instruments []string
		pinned      []Term
	}{
		"not pinned":   {[]string{"c"}, pinned},
		"incomplete":   {[]string{"broken"}, pinned},
		"pinned twice": {[]string{"a"}, []Term{term("a"), term("a")}},
	} {
		if got, ok := ReferencedTerms(tc.instruments, tc.pinned); ok {
			t.Errorf("%s: accepted %v", name, got)
		}
	}
}
