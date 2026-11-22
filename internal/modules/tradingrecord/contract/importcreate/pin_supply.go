package importcreate

// PinBuildBindings identifies measured immutable executables, not semantic digests.
type PinBuildBindings struct {
	ProducerSHA256 string
	ReaderSHA256   string
	ComputeSHA256  string
}

// PinSupportBinding contains independent report inputs. Finished evidence/manifest/
// release digests are deliberately absent to avoid circular commitments.
// A trusted verifier must establish that the report covers this exact tuple.
type PinSupportBinding struct {
	ProfileID             string
	DataPolicyVersion     string
	RetentionPolicy       string
	MaskingPolicyVersion  string
	EvidenceRetention     string
	DeletionPolicyVersion string
	VersionSetJSON        string
	TermsID               string
	TermsSHA256           string
	Builds                PinBuildBindings
	ReportSHA256          string
}
