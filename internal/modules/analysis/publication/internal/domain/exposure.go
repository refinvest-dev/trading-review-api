package domain

import (
	"maps"
	"strings"
)

// baselineGroup is one list of prior episodes that pairs share (ADR-107).
type baselineGroup struct {
	unit     UnitFacts
	currency string
	// length is the number of its episodes and longest the largest number a pair takes from them.
	length  int64
	longest int64
}

func (v *verifier) exposure(s *shape, available bool, value any) {
	values := s.object(value, "pairCount", "increasedCount", "equalCount", "decreasedCount",
		"medianNextEntryVsLossEpisodeRatio", "ratioDistribution", "percentageDeltaDistribution",
		"absoluteDeltaByCurrency", fieldBaselineGroups, fieldPairs)
	for _, name := range []string{"pairCount", "increasedCount", "equalCount", "decreasedCount"} {
		s.integer(values[name])
	}
	s.rationalWhen(available, values["medianNextEntryVsLossEpisodeRatio"])
	s.distributionWhen(available, values["ratioDistribution"])
	s.distributionWhen(available, values["percentageDeltaDistribution"])

	currencies := ordered{shape: s, unique: true}
	deltas := s.array(values["absoluteDeltaByCurrency"])
	s.require(available || len(deltas) == 0)
	for _, item := range deltas {
		delta := s.object(item, "currency", "distribution")
		currencies.next(s.text(delta["currency"]))
		s.distribution(delta["distribution"])
	}

	groups := v.baselineGroups(s, values[fieldBaselineGroups])
	pairs := s.array(values[fieldPairs])
	if values["pairCount"] != number(int64(len(pairs))) {
		v.reject(stepCounts, CodeCount)
	}
	order := ordered{shape: s, unique: true}
	for _, item := range pairs {
		order.next(v.pair(s, item, groups)...)
	}
	for _, group := range groups {
		// Less than its length leaves an episode or the whole group unused, and more is not in it.
		if group.longest != group.length {
			v.reject(stepReferences, CodeEvidenceReference)
		}
	}
}

func (v *verifier) baselineGroups(s *shape, value any) map[string]*baselineGroup {
	items := s.array(value)
	groups := make(map[string]*baselineGroup, len(items))
	order := ordered{shape: s, unique: true}
	for _, item := range items {
		g := s.object(item, fieldBaselineGroupID, "instrumentId", "direction", "currency", "episodeIds")
		id, instrument := s.text(g[fieldBaselineGroupID]), s.text(g["instrumentId"])
		direction, currency := s.oneOf(g["direction"], "LONG", "SHORT"), s.text(g["currency"])
		s.require(id == strings.Join([]string{instrument, direction, currency}, ":"))
		order.next(id)

		// These are in the order of time, which is the producer's to keep.
		episodes := s.array(g["episodeIds"])
		s.require(len(episodes) > 0)
		seen := make(map[string]bool, len(episodes))
		for _, episode := range episodes {
			unit := v.unit(s, episode)
			s.require(!seen[unit])
			seen[unit], v.baselines[unit] = true, true
		}
		groups[id] = &baselineGroup{unit: UnitFacts{InstrumentID: instrument, Direction: direction},
			currency: currency, length: int64(len(episodes))}
	}

	return groups
}

// pair checks one loss and entry pair and returns its sort key.
func (v *verifier) pair(s *shape, value any, groups map[string]*baselineGroup) []string {
	pair := s.object(value, "lossId", "entryId", "currency", "lossNotional", "entryNotional", "absoluteDelta",
		"ratio", "percentageDelta", "sameInstrument", "sameDirection", fieldBaselineGroupID, "baselineEpisodeCount",
		"baselineMedian", "baselineRatio", "baselineDelta", "baselineReason")
	loss, entry, currency := v.unit(s, pair["lossId"]), v.unit(s, pair["entryId"]), s.text(pair["currency"])
	for _, name := range []string{"lossNotional", "entryNotional", "absoluteDelta"} {
		s.decimal(pair[name])
	}
	s.rational(pair["ratio"])
	s.rational(pair["percentageDelta"])
	s.boolean(pair["sameInstrument"])
	s.boolean(pair["sameDirection"])

	count := s.integer(pair["baselineEpisodeCount"])
	name, named := s.nullableText(pair[fieldBaselineGroupID])
	s.require(named == (count > 0))
	if named {
		v.referBaseline(groups[name], entry, currency, count)
	}

	reason, lacking := s.nullableText(pair["baselineReason"])
	s.require(!lacking || reason == reasonFewBaselines || reason == reasonZeroDenominator)
	s.require(lacking || pair["baselineMedian"] != nil)
	s.rationalWhen(pair["baselineMedian"] != nil, pair["baselineMedian"])
	s.rationalWhen(!lacking, pair["baselineRatio"])
	s.rationalWhen(!lacking, pair["baselineDelta"])

	return []string{loss, entry, currency}
}

// referBaseline checks that the group is the one of the entry, and notes how many of its episodes the pair takes.
func (v *verifier) referBaseline(group *baselineGroup, entry, currency string, count int64) {
	if group == nil || group.currency != currency || group.unit != v.references.Units[entry] {
		v.reject(stepReferences, CodeEvidenceReference)
		return
	}
	group.longest = max(group.longest, count)
}

// priorBaselines checks that the episodes of all groups are the units of the PRIOR_BASELINE memberships.
func (v *verifier) priorBaselines() {
	members := 0
	for _, membership := range v.verified.Memberships {
		if membership.MetricID != metricExposure || membership.Role != roleBaseline {
			continue
		}
		members++
		if !v.baselines[membership.UnitID] {
			v.reject(stepReferences, CodeEvidenceReference)
		}
	}
	if members != len(v.baselines) {
		v.reject(stepReferences, CodeEvidenceReference)
	}
}

// publicPairs are the canonical JSON of the public pairs of the exposure Metric, in their order. The group a pair
// takes its baseline from is not public.
func publicPairs(value any) ([]string, error) {
	items := value.(map[string]any)[fieldPairs].([]any)
	pairs := make([]string, 0, len(items))
	for _, item := range items {
		public := maps.Clone(item.(map[string]any))
		delete(public, fieldBaselineGroupID)
		raw, err := marshal(public)
		if err != nil {
			return nil, err
		}
		pairs = append(pairs, string(raw))
	}

	return pairs, nil
}

// publicValues are the values of a Metric that its public response shows. The pairs are read by a query of their
// own, and the groups are not public (ADR-107). Both also stay in the stored payload.
func publicValues(value any) any {
	values, ok := value.(map[string]any)
	if !ok {
		return value
	}
	public := maps.Clone(values)
	delete(public, fieldPairs)
	delete(public, fieldBaselineGroups)

	return public
}
