// Package domain derives the values of a published LedgerRevision that ADR-103 defines over stored facts.
package domain

import (
	"cmp"
	"slices"
	"time"
)

// Observation is what one source file covered. Both times are zero for a file without an observed row.
type Observation struct{ Earliest, Latest time.Time }

// Period is a half-open range.
type Period struct{ Start, End time.Time }

// ObservedPeriod spans both files. Source times have a precision of one second, so the end is one second
// after the last of them. It reports false when no file was observed or the times are out of order.
func ObservedPeriod(files []Observation) (Period, bool) {
	var period Period
	for _, file := range files {
		if file.Earliest.IsZero() && file.Latest.IsZero() {
			continue
		}
		if file.Earliest.IsZero() || file.Latest.Before(file.Earliest) {
			return Period{}, false
		}

		if period.Start.IsZero() || file.Earliest.Before(period.Start) {
			period.Start = file.Earliest
		}
		if end := file.Latest.Add(time.Second); end.After(period.End) {
			period.End = end
		}
	}

	return period, !period.Start.IsZero()
}

// Completeness tells whether the reconstruction starts and ends inside the observed files.
type Completeness string

const (
	Complete      Completeness = "COMPLETE"
	LeftCensored  Completeness = "LEFT_CENSORED"
	RightCensored Completeness = "RIGHT_CENSORED"
	BothCensored  Completeness = "BOTH_CENSORED"
	Indeterminate Completeness = "INDETERMINATE"
)

// CompletenessOf takes the distinct reconstruction statuses of the Review Units, none for a Revision without
// units. It reports false for a status that no published unit can have.
func CompletenessOf(statuses []string) (Completeness, bool) {
	var left, right bool
	undecided := len(statuses) == 0
	for _, status := range statuses {
		switch status {
		case "COMPLETE":
		case "LEFT_CENSORED":
			left = true
		case "RIGHT_CENSORED":
			right = true
		case "INCONSISTENT", "UNSUPPORTED":
			undecided = true
		default:
			return "", false
		}
	}

	switch {
	case undecided:
		return Indeterminate, true
	case left && right:
		return BothCensored, true
	case left:
		return LeftCensored, true
	case right:
		return RightCensored, true
	default:
		return Complete, true
	}
}

// Term is one instrument as the normalization Run pinned it.
type Term struct{ InstrumentID, VenueSymbol, SettlementAsset, ContractMultiplier, Version string }

// ReferencedTerms returns the pinned terms of the instruments that the records name, by instrument ID. It
// reports false when an instrument has no complete term or more than one.
func ReferencedTerms(instruments []string, pinned []Term) ([]Term, bool) {
	terms := make(map[string]Term, len(pinned))
	for _, term := range pinned {
		if _, duplicate := terms[term.InstrumentID]; duplicate {
			return nil, false
		}
		terms[term.InstrumentID] = term
	}

	referenced := make([]Term, 0, len(instruments))
	for _, instrument := range instruments {
		term := terms[instrument]
		if term.InstrumentID == "" || term.VenueSymbol == "" || term.SettlementAsset == "" ||
			term.ContractMultiplier == "" || term.Version == "" {
			return nil, false
		}
		referenced = append(referenced, term)
	}
	slices.SortFunc(referenced, func(a, b Term) int { return cmp.Compare(a.InstrumentID, b.InstrumentID) })

	return referenced, true
}
