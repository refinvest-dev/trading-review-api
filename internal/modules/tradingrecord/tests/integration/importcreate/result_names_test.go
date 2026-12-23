package importcreate_test

// Names that the tables and the failure columns store. The tests spell them out so that a changed value in
// the rules cannot change what is stored without a failure here.
const (
	sectionCanonicalRecords        = "CANONICAL_RECORDS"
	sectionReconciliationIssues    = "RECONCILIATION_ISSUES"
	sectionReconciliationManifest  = "RECONCILIATION_MANIFEST"
	sectionReconciliationMatches   = "RECONCILIATION_MATCHES"
	sectionReviewUnits             = "REVIEW_UNITS"
	sectionSourceEvidenceSnapshots = "SOURCE_EVIDENCE_SNAPSHOTS"
	sectionSupplementRows          = "ANALYTICS_INPUT_SUPPLEMENT_ROWS"

	codeCountMismatch     = "RESULT_COUNT_MISMATCH"
	codeEvidenceInvalid   = "EVIDENCE_REFERENCE_INVALID"
	codeItemConflict      = "RESULT_ITEM_CONFLICT"
	codePinMismatch       = "RESULT_VERSION_PIN_MISMATCH"
	codeSchemaUnsupported = "RESULT_SCHEMA_UNSUPPORTED"
)
