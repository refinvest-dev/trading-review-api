package domain

import (
	"context"
	"encoding/binary"
	"encoding/json/jsontext"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	analysis "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

// References are the IDs of the pinned Revision that a result may name.
type References struct {
	Units map[string]UnitFacts
	// Evidence is by unit ID.
	Evidence map[string]UnitEvidence
	Records  map[string]bool
}

// UnitFacts are what the baseline group of a review unit has to agree with.
type UnitFacts struct{ InstrumentID, Direction string }

// UnitEvidence is the whole evidence of a review unit, which each of its memberships lists (ADR-108). The IDs are
// distinct and in UTF-16 code unit order.
type UnitEvidence struct{ Allocations, Records, Snapshots []string }

// Verified is what a verified payload is read by later. Nothing in it is computed anew but hashes and counts
// that equal the received ones.
type Verified struct {
	// CountsJSON and SectionDigestsJSON are canonical.
	CountsJSON         string
	SectionDigestsJSON string
	EvidenceHash       string
	ResultHash         string
	Metrics            []MetricProjection
	Memberships        []Membership
	Units              []Unit
	// Pairs are the canonical JSON of the public pairs of the exposure Metric, in the order of the contract.
	Pairs []string
}

// MetricProjection is the canonical JSON of the public values of one Metric.
type MetricProjection struct {
	ID   string
	JSON string
}

type Membership struct {
	ID       string
	MetricID string
	Role     string
	UnitID   string
	// ExclusionReason is empty for every role but EXCLUDED.
	ExclusionReason string
}

// Unit is a review unit that the result classifies or names in a membership.
type Unit struct {
	ID         string
	Classified bool
}

// SortKey is the ID in UTF-16BE, whose byte order is the order of the contract.
func SortKey(id string) []byte {
	units := utf16.Encode([]rune(id))
	key := make([]byte, 0, 2*len(units))
	for _, unit := range units {
		key = binary.BigEndian.AppendUint16(key, unit)
	}

	return key
}

// membershipFrom shares the text of the ID, because a result can have very many memberships.
func membershipFrom(id, metric, unit, role, reason string) Membership {
	unitAt := len(metric) + 1
	roleAt := unitAt + len(unit) + 1
	reasonAt := roleAt + len(role) + 1

	return Membership{ID: id, MetricID: id[:len(metric)], UnitID: id[unitAt : unitAt+len(unit)],
		Role: id[roleAt : roleAt+len(role)], ExclusionReason: id[reasonAt : reasonAt+len(reason)]}
}

// step orders the checks of D14-4. The code of a payload with several faults is the one of its first step.
type step int

const (
	stepShape step = iota + 1
	stepDescriptor
	stepMetricHash
	stepCounts
	stepReferences
	stepSectionHash
	stepResultHash
)

type classification struct{ unit, membership string }

type verifier struct {
	expected   Expected
	descriptor Descriptor
	references References
	// definitions are the pinned Metric definition versions.
	definitions map[string]string

	sections map[string]*section
	// memberships and relations hold the IDs that were referred to and are false until the item itself is seen.
	memberships map[string]bool
	relations   map[string]bool
	classified  []classification
	// baselines are the review units that the baseline groups hold.
	baselines map[string]bool

	failedAt step
	code     string
	verified Verified
}

// Verify reads a payload whose transport hash was checked and returns what to store of it. It holds one item at a
// time, and the IDs that link items. The error is a Rejection when the payload must not be published, and the
// error of the reader or the context otherwise.
func Verify(ctx context.Context, payload io.Reader, e Expected, d Descriptor, references References) (Verified, error) {
	source := &source{ctx: ctx, from: payload}
	v := &verifier{expected: e, descriptor: d, references: references, definitions: e.VersionSet.Definitions(),
		sections: map[string]*section{}, memberships: map[string]bool{}, relations: map[string]bool{},
		baselines: map[string]bool{}}
	for _, kind := range sectionKinds {
		v.sections[kind.field] = newSection(kind)
	}

	root, err := readPayload(source, v.item)
	switch {
	case source.err != nil:
		return Verified{}, source.err
	case err != nil:
		return Verified{}, err
	}
	if err := v.finish(root); err != nil {
		return Verified{}, err
	}

	return v.verified, nil
}

// source keeps the failure of its reader apart from one of the document.
type source struct {
	ctx  context.Context
	from io.Reader
	err  error
}

func (s *source) Read(p []byte) (int, error) {
	if s.err == nil {
		s.err = s.ctx.Err()
	}
	if s.err != nil {
		return 0, s.err
	}
	n, err := s.from.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		s.err = err
	}

	return n, err
}

// reject keeps the code of the earliest step.
func (v *verifier) reject(at step, code string) {
	if v.code == "" || at < v.failedAt {
		v.failedAt, v.code = at, code
	}
}

// item takes the next item of a section. A fault of its shape ends the reading; a later step's does not, because
// a later item can still have a fault of an earlier step.
func (v *verifier) item(field string, value any) error {
	if field == fieldFindings {
		// The V1 rule set, which is still the only one, has none, whatever the counts say.
		v.reject(stepCounts, CodeCount)
		return nil
	}

	checks := map[string]func(*shape, any) string{
		fieldMemberships: v.membership, fieldMetrics: v.metric, fieldObservations: v.observation,
		fieldOutcomes: v.outcome, fieldRelations: v.relation,
	}
	var s shape
	id := checks[field](&s, value)
	if s.code != "" {
		return Rejection{Code: s.code}
	}
	section := v.sections[field]
	if section.count > 0 {
		switch order := canonicaljson.CompareUTF16(section.last, id); {
		case order > 0:
			return Rejection{Code: CodePayloadParse}
		case order == 0:
			v.reject(stepReferences, CodeResultItemDuplicate)
		}
	}
	if field == fieldMetrics {
		if err := v.metricHash(id, value); err != nil {
			return err
		}
	}

	raw, err := marshal(value)
	if err != nil {
		return err
	}
	section.add(id, raw)
	switch field {
	case fieldMemberships:
		v.memberships[id] = true
	case fieldRelations:
		v.relations[id] = true
	}

	return nil
}

// metricHash recomputes the hash of a Metric without that property, and projects its public values.
func (v *verifier) metricHash(id string, value any) error {
	metric := value.(map[string]any)
	received := metric["metricHash"]
	delete(metric, "metricHash")
	raw, err := marshal(metric)
	metric["metricHash"] = received
	if err != nil {
		return err
	}
	if hashOf(raw) != received {
		v.reject(stepMetricHash, CodeSectionHash)
	}

	projection := map[string]any{"id": id}
	for _, name := range []string{"definitionId", "definitionVersion", "status", "findingEligibility",
		"requiredCapabilities", "populationCount", "eligibleCount", "excludedCount", "excludedReasonCounts"} {
		projection[name] = metric[name]
	}
	projection["values"] = publicValues(metric["values"])
	if raw, err = marshal(projection); err != nil {
		return err
	}
	v.verified.Metrics = append(v.verified.Metrics, MetricProjection{ID: id, JSON: string(raw)})
	if id == metricExposure {
		v.verified.Pairs, err = publicPairs(metric["values"])
	}

	return err
}

func (v *verifier) unit(s *shape, value any) string {
	id := s.text(value)
	v.referUnit(id)

	return id
}

func (v *verifier) referUnit(id string) {
	if _, known := v.references.Units[id]; !known {
		v.reject(stepReferences, CodeEvidenceReference)
	}
}

func (v *verifier) record(id string) {
	if !v.references.Records[id] {
		v.reject(stepReferences, CodeEvidenceReference)
	}
}

// refer notes an ID whose item may come later in the payload.
func (v *verifier) refer(items map[string]bool, id string) {
	if !items[id] {
		items[id] = false
	}
}

func (v *verifier) referMembership(metric, id string) {
	if !strings.HasPrefix(id, metric+":") {
		v.reject(stepReferences, CodeEvidenceReference)
	}
	v.refer(v.memberships, id)
}

// finish checks the root and what only the whole payload shows.
func (v *verifier) finish(root map[string]any) error {
	var s shape
	v.root(&s, root)
	if s.code != "" {
		return Rejection{Code: s.code}
	}

	v.resolve()
	v.digests(root)
	if v.code != "" {
		return Rejection{Code: v.code}
	}

	return nil
}

// root checks everything outside the sections against the descriptor.
func (v *verifier) root(s *shape, root map[string]any) {
	d := v.descriptor
	s.object(root, "jobId", "coreLogicalJobId", "coreAnalysisRunId", "attemptToken", "deletionGeneration", "status",
		"targetVersionSet", "analysisConfigHash", "inputHash", "inputHashSpecificationVersion", "resultSchemaVersion",
		"resultHashSpecificationVersion", "counts", "sectionDigests", "resultDigestManifest", fieldOutcomes,
		fieldObservations, fieldMetrics, fieldRelations, fieldMemberships, fieldFindings, "evidenceHash", "resultHash",
		"createdAt", "terminalAt")
	s.oneOf(root["status"], "COMPLETED")
	s.oneOf(root["resultSchemaVersion"], analysis.ResultSchemaVersion)
	s.oneOf(root["resultHashSpecificationVersion"], analysis.ResultHashSpecification)
	s.moment(root["createdAt"])
	s.moment(root["terminalAt"])
	generation := s.integer(root["deletionGeneration"])
	s.sha256(root["evidenceHash"])
	s.sha256(root["resultHash"])
	countsShape(s, root["counts"])
	digestsShape(s, root["sectionDigests"])
	s.require(root["resultDigestManifest"] != nil)
	if s.code != "" {
		return
	}

	pin, err := marshal(root["targetVersionSet"])
	if err != nil || !v.expected.pinned(pin) {
		s.fail(CodeVersionPin)
		return
	}
	if !sameJSON(root["counts"], d.Counts) {
		v.reject(stepDescriptor, CodeCount)
	}
	if root["jobId"] != d.JobID || root["coreLogicalJobId"] != d.LogicalJobID || root["coreAnalysisRunId"] != d.RunID ||
		root["attemptToken"] != d.AttemptToken || generation != d.DeletionGeneration ||
		root["analysisConfigHash"] != d.ConfigHash || root["inputHash"] != d.InputHash ||
		root["inputHashSpecificationVersion"] != d.InputHashSpecification ||
		!sameJSON(root["sectionDigests"], d.SectionDigests) || root["evidenceHash"] != d.EvidenceHash ||
		root["resultHash"] != d.ResultHash {
		v.reject(stepDescriptor, CodeResultHash)
	}
}

func countsShape(s *shape, value any) {
	names := make([]string, len(sectionKinds))
	for i, kind := range sectionKinds {
		names[i] = kind.count
	}
	counts := s.object(value, names...)
	for _, name := range names {
		s.integer(counts[name])
	}
}

func digestsShape(s *shape, value any) {
	digests := s.array(value)
	s.require(len(digests) == len(sectionKinds))
	for i, item := range digests {
		digest := s.object(item, "sectionType", "itemCount", "hashSpecificationVersion", "sectionHash")
		s.integer(digest["itemCount"])
		s.oneOf(digest["hashSpecificationVersion"], analysis.ResultHashSpecification)
		s.sha256(digest["sectionHash"])
		name := s.text(digest["sectionType"])
		s.canonical(i >= len(sectionKinds) || name == sectionKinds[i].name)
	}
}

// resolve checks the references between items and collects the review units.
func (v *verifier) resolve() {
	for _, items := range []map[string]bool{v.memberships, v.relations} {
		for _, seen := range items {
			if !seen {
				v.reject(stepReferences, CodeEvidenceReference)
			}
		}
	}

	v.priorBaselines()

	units := make(map[string]bool, len(v.classified))
	unitOf := make(map[string]string, len(v.verified.Memberships))
	for _, membership := range v.verified.Memberships {
		units[membership.UnitID] = false
		unitOf[membership.ID] = membership.UnitID
	}
	for _, outcome := range v.classified {
		units[outcome.unit] = true
		if unitOf[outcome.membership] != outcome.unit {
			v.reject(stepReferences, CodeEvidenceReference)
		}
	}
	v.verified.Units = make([]Unit, 0, len(units))
	for id, classified := range units {
		v.verified.Units = append(v.verified.Units, Unit{ID: id, Classified: classified})
	}
	slices.SortFunc(v.verified.Units, func(a, b Unit) int { return canonicaljson.CompareUTF16(a.ID, b.ID) })
}

// digests compares the counts and hashes of the items that were read with the received ones, and builds the
// manifest and its hash from them (D14-4, steps 6, 8 and 9).
func (v *verifier) digests(root map[string]any) {
	counts := make(map[string]any, len(sectionKinds))
	digests := make([]any, len(sectionKinds))
	received := root["sectionDigests"].([]any)
	for i, kind := range sectionKinds {
		section := v.sections[kind.field]
		sum := section.sum()
		counts[kind.count] = number(section.count)
		digests[i] = digestOf(kind, section.count, sum)
		if kind.field == fieldMemberships {
			v.verified.EvidenceHash = sum
		}
		if received[i].(map[string]any)["itemCount"] != number(section.count) {
			v.reject(stepCounts, CodeCount)
		}
	}
	if !sameJSON(counts, root["counts"]) || v.sections[fieldMetrics].count != metricCount {
		v.reject(stepCounts, CodeCount)
	}
	if !sameJSON(digests, received) || root["evidenceHash"] != v.verified.EvidenceHash {
		v.reject(stepSectionHash, CodeSectionHash)
	}

	manifest := map[string]any{
		"resultHashSpecificationVersion": analysis.ResultHashSpecification,
		"resultSchemaVersion":            analysis.ResultSchemaVersion,
		"inputHash":                      v.expected.InputHash,
		"inputHashSpecificationVersion":  analysis.InputHashSpecification,
		"analysisConfigHash":             v.expected.ConfigHash,
		"targetVersionSet":               v.expected.VersionSet.Wire(),
		"counts":                         counts,
		"sectionDigests":                 digests,
	}
	sum, err := canonicaljson.Hash(manifest)
	if err != nil || !sameJSON(manifest, root["resultDigestManifest"]) || root["resultHash"] != sum {
		v.reject(stepResultHash, CodeResultHash)
	}
	v.verified.ResultHash = sum

	// The arrays hold nothing that Marshal refuses.
	countsJSON, _ := canonicaljson.Marshal(counts)
	digestsJSON, _ := canonicaljson.Marshal(digests)
	v.verified.CountsJSON, v.verified.SectionDigestsJSON = string(countsJSON), string(digestsJSON)
}

// readPayload reads the document once. Items of sections go to accept as they arrive and the returned root has
// true in their place. Duplicate names and invalid UTF-8 are refused by the decoder.
func readPayload(payload io.Reader, accept func(field string, value any) error) (map[string]any, error) {
	r := payloadReader{decoder: jsontext.NewDecoder(payload)}
	root := map[string]any{}
	err := r.members(func(name string) error {
		if !slices.ContainsFunc(sectionKinds, func(kind sectionKind) bool { return kind.field == name }) {
			value, err := r.value()
			root[name] = value
			return err
		}
		root[name] = true
		if r.decoder.PeekKind() != '[' {
			return r.refuse(CodeSchema)
		}
		return r.elements(func(value any) error { return accept(name, value) })
	})
	if err == nil {
		// Nothing may follow the document.
		if _, end := r.decoder.ReadToken(); !errors.Is(end, io.EOF) {
			err = Rejection{Code: CodePayloadParse}
		}
	}
	if err != nil && RejectionCode(err) == "" {
		err = Rejection{Code: CodePayloadParse}
	}

	return root, err
}

// maxDepth is more than any item of the schema nests.
const maxDepth = 32

type payloadReader struct{ decoder *jsontext.Decoder }

// refuse reports the value that starts next, unless the document is broken there.
func (r *payloadReader) refuse(code string) error {
	if r.decoder.PeekKind() == 0 {
		code = CodePayloadParse
	}

	return Rejection{Code: code}
}

func (r *payloadReader) token() (jsontext.Token, error) {
	token, err := r.decoder.ReadToken()
	if err == nil && r.decoder.StackDepth() > maxDepth {
		return token, Rejection{Code: CodeSchema}
	}

	return token, err
}

// members calls each for every property of the object that starts next.
func (r *payloadReader) members(each func(name string) error) error {
	if r.decoder.PeekKind() != '{' {
		return r.refuse(CodeSchema)
	}
	if _, err := r.token(); err != nil {
		return err
	}
	for r.decoder.PeekKind() != '}' {
		name, err := r.token()
		if err != nil {
			return err
		}
		if err := each(name.String()); err != nil {
			return err
		}
	}
	_, err := r.token()

	return err
}

// elements calls each for every value of the array that starts next.
func (r *payloadReader) elements(each func(value any) error) error {
	if _, err := r.token(); err != nil {
		return err
	}
	for r.decoder.PeekKind() != ']' {
		value, err := r.value()
		if err != nil {
			return err
		}
		if err := each(value); err != nil {
			return err
		}
	}
	_, err := r.token()

	return err
}

// value reads one value into the types canonicaljson accepts, keeping the spelling of numbers.
func (r *payloadReader) value() (any, error) {
	switch r.decoder.PeekKind() {
	case '{':
		object := map[string]any{}
		err := r.members(func(name string) error {
			value, err := r.value()
			object[name] = value
			return err
		})
		return object, err
	case '[':
		items := []any{}
		err := r.elements(func(value any) error {
			items = append(items, value)
			return nil
		})
		return items, err
	}

	token, err := r.token()
	if err != nil {
		return nil, err
	}
	switch token.Kind() {
	case 'n':
		return nil, nil
	case 't', 'f':
		return token.Bool(), nil
	case '0':
		return safeInteger(token.String())
	default:
		text := token.String()
		// PostgreSQL cannot store a NUL character.
		if strings.IndexByte(text, 0) >= 0 {
			return nil, Rejection{Code: CodeSchema}
		}
		return text, nil
	}
}

// safeInteger refuses a number outside the non-negative safe integers, which no property of the schema takes.
func safeInteger(text string) (any, error) {
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil || !canonicaljson.IsInteger(text) || n > canonicaljson.MaxSafeInteger {
		return nil, Rejection{Code: CodePayloadParse}
	}

	return number(n), nil
}
