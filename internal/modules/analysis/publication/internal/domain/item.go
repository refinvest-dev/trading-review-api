package domain

import (
	"strings"

	analysis "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
)

const (
	metricReentry  = "ENTRY_WITHIN_WINDOW_AFTER_LOSS"
	metricExposure = "INITIAL_EXPOSURE_CHANGE_AFTER_LOSS"
	metricHolding  = "WIN_LOSS_HOLDING_DURATION_DIFFERENCE"

	statusAvailable = "AVAILABLE"

	roleExcluded = "EXCLUDED"
	roleBoundary = "SELECTION_BOUNDARY"

	reasonZeroDenominator = "ZERO_DENOMINATOR"
	reasonFewBaselines    = "INSUFFICIENT_PRIOR_BASELINE"

	// maxIdentity bounds an ID this service indexes. A longer one does not fit an index row.
	maxIdentity = 1024
)

// Every check below is of the structure the result contract gives an item, and none of a computed value. What an
// item refers to is noted and resolved when the payload is read (D14-4, step 7).

func relationOf(lossID string) string { return lossID + ":" + metricReentry }

// metric checks one Metric and returns its ID.
func (v *verifier) metric(s *shape, value any) string {
	m := s.object(value, "metricId", "definitionId", "definitionVersion", "status", "findingEligibility",
		"requiredCapabilities", "populationCount", "eligibleCount", "excludedCount", "excludedReasonCounts",
		"scalarInputs", "relationIds", "membershipIds", "values", "metricHash")
	definition := v.definition(s, m)
	id := s.text(m["metricId"])
	s.require(id == definition)
	status := s.oneOf(m["status"], statusAvailable, "INSUFFICIENT_SAMPLE", "MISSING_CAPABILITY", "NOT_APPLICABLE")
	s.oneOf(m["findingEligibility"], "ELIGIBLE", "INELIGIBLE_SAMPLE", "INELIGIBLE_METRIC_STATUS")
	s.identifiers(m["requiredCapabilities"])
	s.sha256(m["metricHash"])

	population := s.integer(m["populationCount"])
	if eligible, excluded := s.integer(m["eligibleCount"]), s.integer(m["excludedCount"]); population != eligible+excluded {
		v.reject(stepCounts, CodeCount)
	}
	reasons, ok := m["excludedReasonCounts"].(map[string]any)
	s.require(ok)
	for _, count := range reasons {
		s.integer(count)
	}

	v.scalars(s, m["scalarInputs"])
	for _, relation := range s.identifiers(m["relationIds"]) {
		v.refer(v.relations, relation)
	}
	for _, membership := range s.identifiers(m["membershipIds"]) {
		v.referMembership(id, membership)
	}

	available := status == statusAvailable
	switch definition {
	case metricReentry:
		v.reentry(s, available, m["values"])
	case metricExposure:
		v.exposure(s, available, m["values"])
	case metricHolding:
		v.holding(s, available, m["values"])
	}

	return id
}

// definition checks the definition an item names against the pinned versions.
func (v *verifier) definition(s *shape, item map[string]any) string {
	id := s.oneOf(item["definitionId"], metricReentry, metricExposure, metricHolding)
	if version := s.text(item["definitionVersion"]); s.code == "" && version != v.definitions[id] {
		s.fail(CodeVersionPin)
	}

	return id
}

func (v *verifier) reentry(s *shape, available bool, value any) {
	values := s.object(value, "eligibleLossCount", "lossWithEntryCount", "relatedEntryCount", "sameSymbolCount",
		"differentSymbolCount", "sameInstrumentRelatedEntryCount", "differentInstrumentRelatedEntryCount",
		"entryWithinWindowRate", "elapsedTimeDistribution")
	for _, name := range []string{"eligibleLossCount", "lossWithEntryCount", "relatedEntryCount", "sameSymbolCount",
		"differentSymbolCount", "sameInstrumentRelatedEntryCount", "differentInstrumentRelatedEntryCount"} {
		s.integer(values[name])
	}
	s.rationalWhen(available, values["entryWithinWindowRate"])
	s.distributionWhen(available, values["elapsedTimeDistribution"])
}

func (v *verifier) exposure(s *shape, available bool, value any) {
	values := s.object(value, "pairCount", "increasedCount", "equalCount", "decreasedCount",
		"medianNextEntryVsLossEpisodeRatio", "ratioDistribution", "percentageDeltaDistribution",
		"absoluteDeltaByCurrency", "pairs")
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

	pairs := ordered{shape: s, unique: true}
	for _, item := range s.array(values["pairs"]) {
		pair := s.object(item, "lossId", "entryId", "currency", "lossNotional", "entryNotional", "absoluteDelta",
			"ratio", "percentageDelta", "sameInstrument", "sameDirection", "baselineEpisodeIds", "baselineMedian",
			"baselineRatio", "baselineDelta", "baselineReason")
		loss, entry := v.unit(s, pair["lossId"]), v.unit(s, pair["entryId"])
		pairs.next(loss, entry, s.text(pair["currency"]))
		for _, name := range []string{"lossNotional", "entryNotional", "absoluteDelta"} {
			s.decimal(pair[name])
		}
		s.rational(pair["ratio"])
		s.rational(pair["percentageDelta"])
		s.boolean(pair["sameInstrument"])
		s.boolean(pair["sameDirection"])
		for _, baseline := range s.identifiers(pair["baselineEpisodeIds"]) {
			v.referUnit(baseline)
		}

		reason, lacking := s.nullableText(pair["baselineReason"])
		s.require(!lacking || reason == reasonFewBaselines || reason == reasonZeroDenominator)
		s.require(lacking || pair["baselineMedian"] != nil)
		s.rationalWhen(pair["baselineMedian"] != nil, pair["baselineMedian"])
		s.rationalWhen(!lacking, pair["baselineRatio"])
		s.rationalWhen(!lacking, pair["baselineDelta"])
	}
}

func (v *verifier) holding(s *shape, available bool, value any) {
	values := s.object(value, "winCount", "lossCount", "breakevenCount", "unavailableCount", "winDistribution",
		"lossDistribution", "medianDifferenceMicroseconds", "medianRatio", "medianRatioReason")
	for _, name := range []string{"winCount", "lossCount", "breakevenCount", "unavailableCount"} {
		s.integer(values[name])
	}
	s.distributionWhen(available, values["winDistribution"])
	s.distributionWhen(available, values["lossDistribution"])
	s.rationalWhen(available, values["medianDifferenceMicroseconds"])

	reason, undefined := s.nullableText(values["medianRatioReason"])
	s.require(!undefined || available && reason == reasonZeroDenominator)
	s.rationalWhen(available && !undefined, values["medianRatio"])
}

// scalars checks scalar inputs or attributes, in the order (reviewUnitId, name, value).
func (v *verifier) scalars(s *shape, value any) {
	order := ordered{shape: s}
	for _, item := range s.array(value) {
		input := s.object(item, "reviewUnitId", "name", "value")
		text, ok := input["value"].(string)
		s.require(ok)
		order.next(v.unit(s, input["reviewUnitId"]), s.text(input["name"]), text)
	}
}

func (v *verifier) observation(s *shape, value any) string {
	item, _ := value.(map[string]any)
	names := []string{"observationId", "definitionId", "definitionVersion", "subjectReviewUnitIds", "observedAt",
		"attributes", "relationIds", "membershipIds"}
	// The schema allows this one without giving it a meaning, so only its form is checked.
	if hash, present := item["metricHash"]; present {
		names = append(names, "metricHash")
		s.sha256(hash)
	}
	o := s.object(value, names...)
	id, definition := s.text(o["observationId"]), v.definition(s, o)
	s.moment(o["observedAt"])
	v.scalars(s, o["attributes"])

	subjects, relations := s.identifiers(o["subjectReviewUnitIds"]), s.identifiers(o["relationIds"])
	for _, subject := range subjects {
		v.referUnit(subject)
	}
	for _, relation := range relations {
		v.refer(v.relations, relation)
	}
	for _, membership := range s.identifiers(o["membershipIds"]) {
		v.referMembership(definition, membership)
	}
	s.require(id == observationOf(definition, subjects, relations))

	return id
}

// observationOf is the ID the contract gives an observation, or an empty string when its subjects and relations
// are not those of its definition.
func observationOf(definition string, subjects, relations []string) string {
	switch {
	case definition == metricReentry && len(subjects) == 1 && len(relations) == 1 &&
		relations[0] == relationOf(subjects[0]):
		return definition + ":" + subjects[0] + ":" + relations[0]
	case definition == metricExposure && len(subjects) == 2 && len(relations) == 1:
		for i, loss := range subjects {
			if relations[0] == relationOf(loss) {
				return definition + ":" + loss + ":" + subjects[1-i]
			}
		}
	case definition == metricHolding && len(subjects) == 1 && len(relations) == 0:
		return definition + ":" + subjects[0] + ":0"
	}

	return ""
}

func (v *verifier) relation(s *shape, value any) string {
	r := s.object(value, "relationId", "lossId", "closedAt", "candidates", "relatedEntryIds", "elapsedMicroseconds",
		"membershipIds")
	id, loss := s.text(r["relationId"]), v.unit(s, r["lossId"])
	s.require(id == relationOf(loss))
	s.moment(r["closedAt"])
	if r["elapsedMicroseconds"] != nil {
		s.integer(r["elapsedMicroseconds"])
	}

	order := ordered{shape: s}
	for _, item := range s.array(r["candidates"]) {
		candidate := s.object(item, "entryId", "role", "openedAt", "membershipId")
		entry := v.unit(s, candidate["entryId"])
		role := s.oneOf(candidate["role"], "REVERSAL_SEPARATE", "SAME_TIMESTAMP", "AFTER_WINDOW",
			"MISSING_STABLE_EPISODE_TIME", "SELECTED_EARLIEST", "LATER_NOT_LINKED")
		// A candidate without a time comes last. The time is compared as text, as every sort key is.
		missing, opened := "1", ""
		if candidate["openedAt"] != nil {
			missing, opened = "0", s.moment(candidate["openedAt"])
		}
		order.next(missing, opened, entry, role)
		v.referMembership(metricReentry, s.text(candidate["membershipId"]))
	}
	for _, entry := range s.identifiers(r["relatedEntryIds"]) {
		v.referUnit(entry)
	}
	for _, membership := range s.identifiers(r["membershipIds"]) {
		v.referMembership(metricReentry, membership)
	}

	return id
}

func (v *verifier) outcome(s *shape, value any) string {
	o := s.object(value, "reviewUnitId", "outcome", "netTradingPnl", "settlementCurrency", "allocatedReportedPnl",
		"allocatedFees", "membershipId")
	unit := v.unit(s, o["reviewUnitId"])
	s.oneOf(o["outcome"], "LOSS", "BREAKEVEN", "WIN", "UNAVAILABLE")
	if o["netTradingPnl"] != nil {
		s.decimal(o["netTradingPnl"])
	}
	s.nullableText(o["settlementCurrency"])
	for _, name := range []string{"allocatedReportedPnl", "allocatedFees"} {
		order := ordered{shape: s}
		for _, item := range s.array(o[name]) {
			amount := s.object(item, "recordId", "amount", "currency")
			record := s.text(amount["recordId"])
			order.next(record, s.text(amount["currency"]))
			s.decimal(amount["amount"])
			v.evidence(v.references.Records, record)
		}
	}
	v.classified = append(v.classified, classification{unit: unit, membership: s.text(o["membershipId"])})

	return unit
}

func (v *verifier) membership(s *shape, value any) string {
	m := s.object(value, "membershipId", "metricId", "reviewUnitId", "role", "exclusionReason", "reasons",
		"allocationRecordIds", "canonicalRecordIds", "sourceEvidenceSnapshotIds")
	id, unit := s.text(m["membershipId"]), v.unit(s, m["reviewUnitId"])
	metric := s.oneOf(m["metricId"], metricReentry, metricExposure, metricHolding)
	role := s.oneOf(m["role"], analysis.MembershipRoles()...)
	reason, excluded := s.nullableText(m["exclusionReason"])
	s.require(excluded == (role == roleExcluded) && len(id) <= maxIdentity &&
		id == strings.Join([]string{metric, unit, role, reason}, ":"))

	// The contract leaves reasons empty for every role but EXCLUDED. Compute also gives a SELECTION_BOUNDARY the
	// reasons it audited, so those are only required to be a sorted set.
	reasons := s.identifiers(m["reasons"])
	switch role {
	case roleExcluded:
		s.require(len(reasons) == 1 && reasons[0] == reason)
	case roleBoundary:
	default:
		s.require(len(reasons) == 0)
	}

	for _, allocation := range s.identifiers(m["allocationRecordIds"]) {
		if !v.references.Allocations[Allocation{UnitID: unit, ID: allocation}] {
			v.reject(stepReferences, CodeEvidenceReference)
		}
	}
	for _, record := range s.identifiers(m["canonicalRecordIds"]) {
		v.evidence(v.references.Records, record)
	}
	for _, snapshot := range s.identifiers(m["sourceEvidenceSnapshotIds"]) {
		v.evidence(v.references.Snapshots, snapshot)
	}

	if s.code == "" {
		v.verified.Memberships = append(v.verified.Memberships, membershipFrom(id, metric, unit, role, reason))
	}

	return id
}
