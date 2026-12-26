package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"hash"
	"strconv"

	analysis "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

// The root properties of the payload that are arrays of items.
const (
	fieldMemberships  = "evidenceMembership"
	fieldFindings     = "findings"
	fieldMetrics      = "metrics"
	fieldObservations = "observations"
	fieldOutcomes     = "outcomeClassifications"
	fieldRelations    = "relations"
)

// The arrays of the exposure Metric that its public values leave out.
const (
	fieldPairs          = "pairs"
	fieldBaselineGroups = "baselineGroups"
)

// fieldBaselineGroupID names a group, both in the group and in the pairs that take their baseline from it.
const fieldBaselineGroupID = "baselineGroupId"

// metricCount is the number of Metrics of every result.
const metricCount = 3

// sectionKind is one public section of the payload.
type sectionKind struct {
	// name is the wire name a digest carries.
	name     string
	field    string
	count    string
	identity string
}

// sectionKinds are in the order of their digests.
var sectionKinds = []sectionKind{
	{"EVIDENCE_MEMBERSHIPS", fieldMemberships, "evidenceMembershipCount", "membershipId"},
	{"FINDINGS", fieldFindings, "findingCount", "findingId"},
	{"METRICS", fieldMetrics, "metricCount", "metricId"},
	{"OBSERVATIONS", fieldObservations, "observationCount", "observationId"},
	{"OUTCOME_CLASSIFICATIONS", fieldOutcomes, "outcomeClassificationCount", "reviewUnitId"},
	{"RELATIONS", fieldRelations, "relationCount", "relationId"},
}

// section hashes the canonical array of its items while they arrive, so that the array is never held.
type section struct {
	kind   sectionKind
	digest hash.Hash
	count  int64
	last   string
}

func newSection(kind sectionKind) *section {
	s := &section{kind: kind, digest: sha256.New()}
	s.digest.Write([]byte("["))

	return s
}

func (s *section) add(id string, canonical []byte) {
	if s.count > 0 {
		s.digest.Write([]byte(","))
	}
	s.digest.Write(canonical)
	s.count++
	s.last = id
}

func (s *section) sum() string {
	s.digest.Write([]byte("]"))

	return hex.EncodeToString(s.digest.Sum(nil))
}

// digestOf is the wire form of a section digest.
func digestOf(kind sectionKind, count int64, sum string) map[string]any {
	return map[string]any{
		"sectionType": kind.name, "itemCount": number(count),
		"hashSpecificationVersion": analysis.ResultHashSpecification, "sectionHash": sum,
	}
}

func number(n int64) json.Number { return json.Number(strconv.FormatInt(n, 10)) }

func hashOf(canonical []byte) string {
	sum := sha256.Sum256(canonical)

	return hex.EncodeToString(sum[:])
}

// marshal writes the canonical form. What it refuses are numbers outside the safe integers.
func marshal(value any) ([]byte, error) {
	raw, err := canonicaljson.Marshal(value)
	if err != nil {
		return nil, Rejection{Code: CodePayloadParse}
	}

	return raw, nil
}
