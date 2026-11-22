package importpins

// NativeOrigin contains copyable references, not ownership or approval authority.
// PreparedSelection keeps its own value copy; no Aggregate ID is allocated here.
type NativeOrigin struct {
	HashRule       string
	ManifestSHA256 string
	ProfileID      string
	EvidenceSHA256 string
	TermsID        string
	TermsSHA256    string
}

const NativeHashRule = "TRADING_IMPORT_NORMALIZATION_PIN_HASH_V1"

func (o NativeOrigin) Validate() error {
	if o.HashRule == "" {
		return ErrInvalidValues
	}
	if o.HashRule != NativeHashRule {
		return ErrUnsupportedProfile
	}
	if !validArtifactID(o.ProfileID) || !validArtifactID(o.TermsID) ||
		!validSHA(o.ManifestSHA256) || !validSHA(o.EvidenceSHA256) || !validSHA(o.TermsSHA256) {
		return ErrInvalidValues
	}
	return nil
}

func validArtifactID(value string) bool {
	if len(value) == 0 || len(value) > 100 {
		return false
	}
	for i := range len(value) {
		c := value[i]
		alphanumeric := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
		if !alphanumeric && (i == 0 || c != '.' && c != '_' && c != '-') {
			return false
		}
	}
	return true
}

func validSHA(value string) bool {
	if len(value) != 64 {
		return false
	}
	for i := range len(value) {
		if c := value[i]; !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
