// Package domain verifies a normalization result and classifies how a Run ends. It has no SQL, HTTP or clock.
package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"slices"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

// Result failure codes besides the ones shared with submit and poll.
const (
	PayloadParseFailed    = "RESULT_PAYLOAD_PARSE_FAILED"
	PayloadStreamAborted  = "RESULT_PAYLOAD_STREAM_ABORTED"
	PayloadLengthMismatch = "RESULT_PAYLOAD_LENGTH_MISMATCH"
	PayloadLimitExceeded  = "RESULT_PAYLOAD_LIMIT_EXCEEDED"
	TransportHashMismatch = "RESULT_TRANSPORT_HASH_MISMATCH"
	EncodingUnsupported   = "RESULT_CONTENT_ENCODING_UNSUPPORTED"
	ResultNotAvailable    = "RESULT_NOT_AVAILABLE"
	InputHashMismatch     = "INPUT_SET_HASH_MISMATCH"
	ItemConflict          = "RESULT_ITEM_CONFLICT"
	CountMismatch         = "RESULT_COUNT_MISMATCH"
	SectionHashMismatch   = "RESULT_SECTION_HASH_MISMATCH"
	ManifestHashMismatch  = "RECONCILIATION_MANIFEST_HASH_MISMATCH"
	ResultHashMismatch    = "RESULT_HASH_MISMATCH"
	EvidenceInvalid       = "EVIDENCE_REFERENCE_INVALID"
)

// StageFormat marks a stage this format wrote; Core uses the same value.
const (
	StageFormatField = "_coreStageFormat"
	StageFormat      = "STREAM_V2"
)

// Sections of a result. The supplement belongs to V2 only.
const (
	ArtifactCoverages       = "ARTIFACT_COVERAGES"
	CanonicalRecords        = "CANONICAL_RECORDS"
	Capabilities            = "CAPABILITIES"
	QualityReport           = "QUALITY_REPORT"
	ReconciliationIssues    = "RECONCILIATION_ISSUES"
	ReconciliationManifest  = "RECONCILIATION_MANIFEST"
	ReconciliationMatches   = "RECONCILIATION_MATCHES"
	ReviewUnits             = "REVIEW_UNITS"
	SourceEvidenceSnapshots = "SOURCE_EVIDENCE_SNAPSHOTS"

	// Nested rows that are staged on their own but hashed inside another section.
	ValidationIssues      = "VALIDATION_ISSUES"
	PositionAllocations   = "POSITION_ALLOCATIONS"
	ExcludedReviewUnits   = "EXCLUDED_REVIEW_UNITS"
	SingletonItemIdentity = "singleton"
)

var sectionsV1 = []string{ArtifactCoverages, CanonicalRecords, Capabilities, QualityReport, ReconciliationIssues,
	ReconciliationManifest, ReconciliationMatches, ReviewUnits, SourceEvidenceSnapshots}

// sectionsV2 keeps the UTF-16 order of the section names, which puts the supplement first.
var sectionsV2 = append([]string{normalizationrun.AnalyticsInputSupplement}, sectionsV1...)

// manifestHashSpecification is what the reconciliation manifest declares under both pairs.
var manifestHashSpecification = normalizationrun.ResultPinV1.HashSpecificationVersion

var (
	rootFields = []string{"jobId", "coreLogicalJobId", "coreNormalizationRunId", "coreImportSessionId",
		"attemptToken", "deletionGeneration", "status", "targetVersionSet", "inputSetHash", "hashSpecificationVersion",
		"resultSchemaVersion", "resultHashSpecificationVersion", "counts", "sectionDigests", "resultDigestManifest",
		"artifactCoverages", "canonicalRecords", "sourceEvidenceSnapshots", "reconciliationManifest", "capability",
		"qualityReport", "ledgerContentHash", "resultHash", "createdAt", "terminalAt"}
	countFields = []string{"artifactCoverageCount", "canonicalRecordCount", "sourceEvidenceSnapshotCount",
		"reviewUnitCount", "positionAllocationCount", "excludedReviewUnitCount", "capabilityCount",
		"validationIssueCount", "reconciliationMatchCount", "reconciliationIssueCount"}
	digestManifestFields = []string{"resultHashSpecificationVersion", "resultSchemaVersion", "inputSetHash",
		"inputHashSpecificationVersion", "targetVersionSet", "counts", "sectionDigests", "reconciliationManifestHash"}
	manifestFields = []string{"manifestVersion", "manifestHashSpecificationVersion", "inputSetHash",
		"executionInputHash", "canonicalRecordSetHash", "qualityReportHash", "instrumentTermsHash", "versionSetHash",
		"sourceArtifactHashesByRole", "counts", "manifestHash", "reconstructionPolicyVersion", "reconciliationVersion",
		"artifactCoverages", "reviewUnits", "reconciliationMatches", "reconciliationIssues", "capability",
		"quantityConservationPassed", "cashFlowConservationPassed"}
	issueIdentityFields = []string{"artifactRole", "sourceRowNumber", "code", "field", "severity"}
	// identityFields names the identity property of each collection section.
	identityFields = map[string]string{ArtifactCoverages: "artifactRole", CanonicalRecords: "recordId",
		SourceEvidenceSnapshots: "snapshotId", ReviewUnits: "reviewUnitId", ReconciliationMatches: "matchId",
		ReconciliationIssues: "issueId"}
)

// rootFieldsFor lists the exact root properties of a document with a supported pair.
func rootFieldsFor(pin normalizationrun.ResultPin) []string {
	if pin == normalizationrun.ResultPinV2 {
		return append(slices.Clone(rootFields), SupplementRootField)
	}
	return rootFields
}

// RootField and ManifestField report whether a property belongs to the V1 documents.
func RootField(name string) bool     { return slices.Contains(rootFields, name) }
func ManifestField(name string) bool { return slices.Contains(manifestFields, name) }

// ResultError carries a safe result failure code.
type ResultError struct{ Code string }

func (e ResultError) Error() string { return "normalization result: " + e.Code }

func resultError(code string) error { return ResultError{Code: code} }

// ResultCode returns the failure code of err, if it carries one.
func ResultCode(err error) (string, bool) {
	var failure ResultError
	if errors.As(err, &failure) {
		return failure.Code, true
	}
	return "", false
}

// ItemIdentity returns the identity a staged item of a section is stored under.
func ItemIdentity(section string, value any) (string, error) {
	identity := ""
	switch section {
	case AnalyticsInputSupplementRows:
		return supplementRowIdentity(value)
	case QualityReport, ReconciliationManifest, normalizationrun.AnalyticsInputSupplement:
		identity = SingletonItemIdentity
	case Capabilities:
		identity, _ = value.(string)
	case ValidationIssues:
		object, ok := value.(map[string]any)
		if !ok {
			return "", resultError(ItemConflict)
		}
		parts := make([]any, len(issueIdentityFields))
		for i, field := range issueIdentityFields {
			parts[i] = object[field]
		}
		raw, err := Canonical(parts)
		if err != nil {
			return "", err
		}
		identity = string(raw)
	default:
		if object, ok := value.(map[string]any); ok {
			identity, _ = object[identityFields[section]].(string)
		}
	}
	if identity == "" {
		return "", resultError(ItemConflict)
	}
	return identity, nil
}

// StageValue is the value stored for an item: canonical spellings and the public ordering of nested arrays.
// The supplement is stored as it was received, so that a wrong spelling or order stays visible to its checks.
func StageValue(section string, raw any) (any, error) {
	if supplementSection(section) {
		if _, ok := raw.(map[string]any); !ok {
			return nil, resultError(SchemaUnsupported)
		}
		return raw, nil
	}
	value, err := Normalize(raw)
	if err != nil || section == Capabilities {
		return value, err
	}
	item, ok := value.(map[string]any)
	if !ok {
		return nil, resultError(SchemaUnsupported)
	}
	var sorter sorter
	switch section {
	case SourceEvidenceSnapshots:
		item["allowlistedFields"] = sorter.objects(item["allowlistedFields"], "name")
	case ReviewUnits:
		item["allocations"] = sorter.objects(item["allocations"], "allocationId")
		item["capability"] = sorter.strings(item["capability"])
		item["exclusionReasons"] = sorter.strings(item["exclusionReasons"])
	case ReconciliationMatches:
		item["candidateReviewUnitIds"] = sorter.strings(item["candidateReviewUnitIds"])
		item["evidenceRecordIds"] = sorter.strings(item["evidenceRecordIds"])
		item["deltas"] = sorter.objects(item["deltas"], "field")
	case ReconciliationIssues:
		item["evidenceRecordIds"] = sorter.strings(item["evidenceRecordIds"])
	case ReconciliationManifest:
		item["artifactCoverages"] = sorter.objects(item["artifactCoverages"], "artifactRole")
		item["capability"] = sorter.strings(item["capability"])
	}
	return item, sorter.err
}

// sorter keeps the first failure while nested arrays are ordered.
type sorter struct{ err error }

func (s *sorter) fail(code string) {
	if s.err == nil {
		s.err = resultError(code)
	}
}

func (s *sorter) array(value any) []any {
	items, ok := value.([]any)
	if !ok {
		s.fail(SchemaUnsupported)
	}
	return items
}

func (s *sorter) objects(value any, field string) []any {
	byKey := map[string]any{}
	for _, raw := range s.array(value) {
		item, ok := raw.(map[string]any)
		if !ok {
			s.fail(SchemaUnsupported)
			continue
		}
		key, _ := item[field].(string)
		if _, duplicate := byKey[key]; key == "" || duplicate {
			s.fail(ItemConflict)
		}
		byKey[key] = item
	}
	out := make([]any, 0, len(byKey))
	for _, key := range canonicaljson.SortedKeys(byKey) {
		out = append(out, byKey[key])
	}
	return out
}

func (s *sorter) strings(value any) []any {
	seen := map[string]any{}
	for _, raw := range s.array(value) {
		text, _ := raw.(string)
		if _, duplicate := seen[text]; text == "" || duplicate {
			s.fail(ItemConflict)
		}
		seen[text] = text
	}
	out := make([]any, 0, len(seen))
	for _, key := range canonicaljson.SortedKeys(seen) {
		out = append(out, key)
	}
	return out
}

// StagedItem is one stored row of a section.
type StagedItem struct{ Section, Identity, ContentHash, JSON string }

// NewStagedItem turns a parsed collection member into its stored row.
func NewStagedItem(section string, raw any) (StagedItem, error) {
	value, err := StageValue(section, raw)
	if err != nil {
		return StagedItem{}, err
	}
	text, err := Canonical(value)
	if err != nil {
		// A number the canonical form cannot hold is a format error in the supplement, not a count.
		if supplementSection(section) {
			err = resultError(SchemaUnsupported)
		}
		return StagedItem{}, err
	}
	identity, err := ItemIdentity(section, value)
	if err != nil {
		return StagedItem{}, err
	}
	sum := sha256.Sum256(text)
	return StagedItem{Section: section, Identity: identity, ContentHash: hex.EncodeToString(sum[:]),
		JSON: string(text)}, nil
}

// Stage reads the stored rows of one Run.
type Stage interface {
	Counts() (map[string]int64, error)
	// Visit passes the rows of a section in their stored UTF-16 identity order.
	Visit(section string, accept func(StagedItem) error) error
}

// ResultExpectation is what the Run pinned.
type ResultExpectation struct {
	RunID, JobID, LogicalJobID, SessionID, AttemptToken string
	Generation                                          int64
	InputFingerprint                                    string
	Versions                                            normalizationrun.VersionSet
	Pin                                                 normalizationrun.ResultPin
	Artifacts                                           []normalizationrun.ArtifactInput
}

// VerifiedResult holds the bounded metadata of a fully verified stage.
type VerifiedResult struct {
	Counts                   map[string]any
	SectionDigests           []any
	ManifestHash, ResultHash string
	LedgerContentHash        string
}

// VerifyStaged recomputes every count, hash and reference of a stage against its stored base document.
func VerifyStaged(base map[string]any, stage Stage, expected ResultExpectation) (VerifiedResult, error) {
	v := verification{stage: stage}
	return v.run(base, expected)
}

type verification struct{ stage Stage }

func (v verification) run(base map[string]any, expected ResultExpectation) (VerifiedResult, error) {
	root := make(map[string]any, len(base))
	for key, value := range base {
		if key != StageFormatField {
			root[key] = value
		}
	}
	if base[StageFormatField] != StageFormat {
		return VerifiedResult{}, resultError(SchemaUnsupported)
	}
	// The pair is compared before the fields: a complete document of the other pair is a mismatch, not a
	// malformed one.
	pin, err := CheckDocumentPin(root, expected.Pin)
	if err != nil {
		return VerifiedResult{}, err
	}
	if !exactly(root, rootFieldsFor(pin)) || root["status"] != "COMPLETED" {
		return VerifiedResult{}, resultError(SchemaUnsupported)
	}
	if err := verifyHeader(root, expected); err != nil {
		return VerifiedResult{}, err
	}

	manifest, err := v.manifest(root)
	if err != nil {
		return VerifiedResult{}, err
	}
	quality, err := v.singleton(QualityReport)
	if err != nil {
		return VerifiedResult{}, err
	}
	if issues, ok := quality["validationIssues"].([]any); !ok || len(issues) != 0 {
		return VerifiedResult{}, resultError(SchemaUnsupported)
	}
	coverages, err := v.small(ArtifactCoverages, 2)
	if err != nil {
		return VerifiedResult{}, err
	}
	capabilities, err := v.small(Capabilities, 64)
	if err != nil {
		return VerifiedResult{}, err
	}

	// The received manifest is hashed with its declared counts, never with the counted ones (ADR-066).
	manifestHash, err := v.objectHash(without(manifest, "manifestHash"), map[string]string{
		"reviewUnits": ReviewUnits, "reconciliationMatches": ReconciliationMatches,
		"reconciliationIssues": ReconciliationIssues})
	if err != nil {
		return VerifiedResult{}, err
	}
	if manifest["manifestHash"] != manifestHash {
		return VerifiedResult{}, resultError(ManifestHashMismatch)
	}
	// The supplement is checked before counts and digests: a changed value has to fail by the rule it breaks.
	var supplement map[string]any
	if pin == normalizationrun.ResultPinV2 {
		if supplement, err = v.supplement(); err != nil {
			return VerifiedResult{}, err
		}
	}
	target, _ := root["targetVersionSet"].(map[string]any)
	if !sameValue(manifest["artifactCoverages"], coverages) || !sameValue(manifest["capability"], capabilities) ||
		manifest["inputSetHash"] != root["inputSetHash"] || manifest["versionSetHash"] != target["versionSetHash"] {
		return VerifiedResult{}, resultError(ItemConflict)
	}
	if !sourceHashesMatch(manifest["sourceArtifactHashesByRole"], expected.Artifacts) {
		return VerifiedResult{}, resultError(EvidenceInvalid)
	}

	staged, err := v.stage.Counts()
	if err != nil {
		return VerifiedResult{}, err
	}
	counts := map[string]any{
		"artifactCoverageCount":       number(staged[ArtifactCoverages]),
		"canonicalRecordCount":        number(staged[CanonicalRecords]),
		"sourceEvidenceSnapshotCount": number(staged[SourceEvidenceSnapshots]),
		"reviewUnitCount":             number(staged[ReviewUnits]),
		"positionAllocationCount":     number(staged[PositionAllocations]),
		"excludedReviewUnitCount":     number(staged[ExcludedReviewUnits]),
		"capabilityCount":             number(staged[Capabilities]),
		"validationIssueCount":        number(staged[ValidationIssues]),
		"reconciliationMatchCount":    number(staged[ReconciliationMatches]),
		"reconciliationIssueCount":    number(staged[ReconciliationIssues]),
	}
	if staged[ArtifactCoverages] != 2 || !sameValue(counts, root["counts"]) || !sameValue(counts, manifest["counts"]) {
		return VerifiedResult{}, resultError(CountMismatch)
	}
	return v.digests(pin, root, manifest, quality, supplement, counts, staged, manifestHash)
}

func (v verification) digests(pin normalizationrun.ResultPin, root, manifest, quality, supplement, counts map[string]any,
	staged map[string]int64, manifestHash string,
) (VerifiedResult, error) {
	sections := sectionsV1
	if pin == normalizationrun.ResultPinV2 {
		sections = sectionsV2
	}
	digests := make([]any, 0, len(sections))
	hashes := map[string]string{}
	for _, section := range sections {
		items, sum := int64(1), manifestHash
		var err error
		switch section {
		case ReconciliationManifest:
		case normalizationrun.AnalyticsInputSupplement:
			sum, err = v.objectHash(supplement, map[string]string{SupplementRowsField: AnalyticsInputSupplementRows})
		case QualityReport:
			sum, err = v.objectHash(quality, map[string]string{"validationIssues": ValidationIssues})
		default:
			items, sum, err = v.arrayHash(section)
			if err == nil && items != staged[section] {
				err = resultError(CountMismatch)
			}
		}
		if err != nil {
			return VerifiedResult{}, err
		}
		hashes[section] = sum
		digests = append(digests, map[string]any{"sectionType": section, "itemCount": number(items),
			"hashSpecificationVersion": pin.HashSpecificationVersion, "sectionHash": sum})
	}
	if !sameValue(digests, root["sectionDigests"]) {
		return VerifiedResult{}, resultError(SectionHashMismatch)
	}
	ledger := hashes[CanonicalRecords]
	if root["ledgerContentHash"] != ledger || manifest["canonicalRecordSetHash"] != ledger ||
		manifest["qualityReportHash"] != hashes[QualityReport] {
		return VerifiedResult{}, resultError(SectionHashMismatch)
	}

	digestManifest := map[string]any{
		"resultHashSpecificationVersion": pin.HashSpecificationVersion,
		"resultSchemaVersion":            pin.SchemaVersion,
		"inputSetHash":                   root["inputSetHash"],
		"inputHashSpecificationVersion":  root["hashSpecificationVersion"],
		"targetVersionSet":               root["targetVersionSet"],
		"counts":                         counts,
		"sectionDigests":                 digests,
		"reconciliationManifestHash":     manifestHash,
	}
	if !sameValue(digestManifest, root["resultDigestManifest"]) {
		return VerifiedResult{}, resultError(ResultHashMismatch)
	}
	resultHash, err := CanonicalHash(digestManifest)
	if err != nil {
		return VerifiedResult{}, err
	}
	if root["resultHash"] != resultHash {
		return VerifiedResult{}, resultError(ResultHashMismatch)
	}
	return VerifiedResult{Counts: counts, SectionDigests: digests, ManifestHash: manifestHash,
		ResultHash: resultHash, LedgerContentHash: ledger}, nil
}

// CheckDocumentPin returns the pair a document declares, which has to be supported and the pinned one.
func CheckDocumentPin(document map[string]any, pinned normalizationrun.ResultPin) (normalizationrun.ResultPin, error) {
	schema, _ := document["resultSchemaVersion"].(string)
	specification, _ := document["resultHashSpecificationVersion"].(string)
	pin := normalizationrun.ResultPin{SchemaVersion: schema, HashSpecificationVersion: specification}
	switch {
	case !pin.Supported():
		return normalizationrun.ResultPin{}, resultError(SchemaUnsupported)
	case pin != pinned:
		return normalizationrun.ResultPin{}, resultError(PinMismatch)
	}
	return pin, nil
}

// verifyHeader checks the shape of the declared counts and the identity of the document against the Run.
func verifyHeader(root map[string]any, expected ResultExpectation) error {
	countsObject, _ := root["counts"].(map[string]any)
	digestObject, _ := root["resultDigestManifest"].(map[string]any)
	if !exactly(countsObject, countFields) || !exactly(digestObject, digestManifestFields) {
		return resultError(SchemaUnsupported)
	}
	target, err := json.Marshal(root["targetVersionSet"])
	if err != nil {
		return resultError(SchemaUnsupported)
	}
	specification, _ := root["hashSpecificationVersion"].(string)
	if root["coreNormalizationRunId"] != expected.RunID || root["jobId"] != expected.JobID ||
		root["coreLogicalJobId"] != expected.LogicalJobID || root["coreImportSessionId"] != expected.SessionID ||
		root["attemptToken"] != expected.AttemptToken || root["deletionGeneration"] != number(expected.Generation) ||
		root["inputSetHash"] != expected.InputFingerprint || !expected.Versions.Matches(specification, target) {
		return resultError(InputHashMismatch)
	}
	return nil
}

// manifest returns the staged manifest, which has to equal the one in the base document.
func (v verification) manifest(root map[string]any) (map[string]any, error) {
	received, err := v.singleton(ReconciliationManifest)
	if err != nil {
		return nil, err
	}
	declared, _ := received["counts"].(map[string]any)
	if !sameValue(root["reconciliationManifest"], received) || !exactly(received, manifestFields) ||
		received["manifestHashSpecificationVersion"] != manifestHashSpecification ||
		!exactly(declared, countFields) {
		return nil, resultError(SchemaUnsupported)
	}
	return StageManifest(received)
}

// StageManifest orders the two bounded arrays the manifest row keeps.
func StageManifest(received map[string]any) (map[string]any, error) {
	manifest := without(received, "")
	var sorter sorter
	manifest["artifactCoverages"] = sorter.objects(manifest["artifactCoverages"], "artifactRole")
	manifest["capability"] = sorter.strings(manifest["capability"])
	return manifest, sorter.err
}

// checkedRow verifies that a stored row still has its content and identity.
func checkedRow(row StagedItem) (any, error) {
	value, err := DecodeStored(row.JSON)
	if err != nil {
		return nil, resultError(SchemaUnsupported)
	}
	sum, err := CanonicalHash(value)
	if err != nil {
		return nil, err
	}
	identity, err := ItemIdentity(row.Section, value)
	if err != nil {
		return nil, err
	}
	if sum != row.ContentHash || identity != row.Identity {
		return nil, resultError(ItemConflict)
	}
	return value, nil
}

// project drops the properties a section hash does not cover.
func project(section string, raw any) (any, error) {
	value, err := StageValue(section, raw)
	if err != nil {
		return nil, err
	}
	if section == Capabilities {
		if _, ok := value.(string); !ok {
			return nil, resultError(SchemaUnsupported)
		}
		return value, nil
	}
	item := value.(map[string]any)
	switch section {
	case CanonicalRecords:
		delete(item, "recordHash")
	case SourceEvidenceSnapshots:
		delete(item, "capturedAt")
	}
	return item, nil
}

func (v verification) singleton(section string) (map[string]any, error) {
	var value map[string]any
	count := 0
	err := v.stage.Visit(section, func(row StagedItem) error {
		if count++; count > 1 {
			return resultError(CountMismatch)
		}
		decoded, err := checkedRow(row)
		if err != nil {
			return err
		}
		object, ok := decoded.(map[string]any)
		if !ok {
			return resultError(SchemaUnsupported)
		}
		value = object
		return nil
	})
	if err == nil && count != 1 {
		err = resultError(CountMismatch)
	}
	return value, err
}

func (v verification) small(section string, maximum int) ([]any, error) {
	items := []any{}
	err := v.stage.Visit(section, func(row StagedItem) error {
		if len(items) >= maximum {
			return resultError(CountMismatch)
		}
		value, err := checkedRow(row)
		if err != nil {
			return err
		}
		projected, err := project(section, value)
		items = append(items, projected)
		return err
	})
	return items, err
}

// writeArray streams a section into the digest one row at a time.
func (v verification) writeArray(digest hash.Hash, section string) (int64, error) {
	count := int64(0)
	digest.Write([]byte("["))
	err := v.stage.Visit(section, func(row StagedItem) error {
		if count > 0 {
			digest.Write([]byte(","))
		}
		count++
		value, err := checkedRow(row)
		if err != nil {
			return err
		}
		if section != ValidationIssues {
			if value, err = project(section, value); err != nil {
				return err
			}
		}
		raw, err := Canonical(value)
		digest.Write(raw)
		return err
	})
	digest.Write([]byte("]"))
	return count, err
}

func (v verification) arrayHash(section string) (int64, string, error) {
	digest := sha256.New()
	count, err := v.writeArray(digest, section)
	return count, hex.EncodeToString(digest.Sum(nil)), err
}

// objectHash hashes a document whose large arrays live in their own sections.
func (v verification) objectHash(source map[string]any, arrays map[string]string) (string, error) {
	digest := sha256.New()
	digest.Write([]byte("{"))
	for i, key := range canonicaljson.SortedKeys(source) {
		if i > 0 {
			digest.Write([]byte(","))
		}
		name, err := Canonical(key)
		if err != nil {
			return "", err
		}
		digest.Write(name)
		digest.Write([]byte(":"))
		if section, streamed := arrays[key]; streamed {
			if _, err := v.writeArray(digest, section); err != nil {
				return "", err
			}
			continue
		}
		normalized, err := normalize(source[key], key)
		if err != nil {
			return "", err
		}
		raw, err := Canonical(normalized)
		if err != nil {
			return "", err
		}
		digest.Write(raw)
	}
	digest.Write([]byte("}"))
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func sourceHashesMatch(value any, artifacts []normalizationrun.ArtifactInput) bool {
	hashes, ok := value.(map[string]any)
	if !ok || len(hashes) != len(artifacts) {
		return false
	}
	for _, artifact := range artifacts {
		if hashes[artifact.Role] != artifact.SHA256 {
			return false
		}
	}
	return true
}

func exactly(object map[string]any, fields []string) bool {
	if len(object) != len(fields) {
		return false
	}
	for _, field := range fields {
		if object[field] == nil {
			return false
		}
	}
	return true
}

func without(object map[string]any, field string) map[string]any {
	out := make(map[string]any, len(object))
	for key, value := range object {
		if key != field {
			out[key] = value
		}
	}
	return out
}

func number(n int64) json.Number { return json.Number(strconv.FormatInt(n, 10)) }
