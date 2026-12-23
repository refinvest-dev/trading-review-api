package importing

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/versionset"

// Policy is an explicit immutable policy selection; no current/default is supplied here.
type Policy struct {
	DataPolicyVersion     string
	RetentionPolicy       string
	MaskingPolicyVersion  string
	EvidenceRetention     string
	DeletionPolicyVersion string
}

// ValidPins validates structure only; registration/hash approval belongs to the provider.
func ValidPins(policy Policy, versions versionset.Versions) bool {
	return policy.valid() && versions.Valid()
}

func (p Policy) valid() bool {
	return versionset.ValidVersion(p.DataPolicyVersion) &&
		versionset.ValidVersion(p.RetentionPolicy) &&
		versionset.ValidVersion(p.MaskingPolicyVersion) &&
		p.EvidenceRetention == "BOOK_LIFECYCLE" &&
		versionset.ValidVersion(p.DeletionPolicyVersion)
}
