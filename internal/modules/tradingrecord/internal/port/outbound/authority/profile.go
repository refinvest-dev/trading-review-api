package authority

// Profile is selected by the server's operation. Its zero value is invalid.
type Profile uint8

const (
	MetadataProfile Profile = iota + 1
	AccountListProfile
	BookListProfile
	AccountCreateProfile
	BookCreateProfile
	ImportCreateProfile
	ImportSessionGetProfile
	ImportSessionListProfile
	ImportArtifactUploadProfile
	BookDeleteProfile
	AccountDeleteProfile
	ImportArtifactDeleteProfile
	ImportValidateProfile
	ImportSessionDeleteProfile
	AnalysisAdmitProfile
	AnalysisRunGetProfile
	AnalysisRunListProfile
	AnalysisReviewGetProfile
	AnalysisMetricGetProfile
	AnalysisUnitListProfile
	AnalysisUnitGetProfile
	AnalysisUnitEvidenceGetProfile
	AnalysisPairListProfile
	LedgerRevisionGetProfile
	LedgerRevisionListProfile
	ImportRetryProfile
)

const AccountListScope = "trading-review:owner:accounts:list"
const BookListScope = "trading-review:owner:books:list"
const AccountCreateScope = "trading-review:owner:accounts:create"
const BookCreateScope = "trading-review:owner:books:create"
const BookDeleteScope = "trading-review:owner:books:delete"
const AccountDeleteScope = "trading-review:owner:accounts:delete"
const ImportCreateScope = "trading-review:import:create"
const ImportSessionGetScope = "trading-review:import:session:read"
const ImportSessionListScope = "trading-review:import:sessions:list"
const ImportArtifactUploadScope = "trading-review:import:upload"
const ImportArtifactDeleteScope = "trading-review:import:artifact:delete"
const ImportValidateScope = "trading-review:import:validate"
const ImportRetryScope = "trading-review:import:retry"
const ImportSessionDeleteScope = "trading-review:import:session:delete"
const AnalysisAdmitScope = "trading-review:analysis:admit"
const AnalysisRunGetScope = "trading-review:analysis:run:read"
const AnalysisRunListScope = "trading-review:analysis:runs:list"
const AnalysisReviewGetScope = "trading-review:analysis:review:read"
const AnalysisMetricGetScope = "trading-review:analysis:metric:read"
const AnalysisUnitListScope = "trading-review:analysis:review-units:list"
const AnalysisUnitGetScope = "trading-review:analysis:review-unit:read"
const AnalysisUnitEvidenceGetScope = "trading-review:analysis:review-unit-evidence:read"
const AnalysisPairListScope = "trading-review:analysis:metric-pairs:list"
const LedgerRevisionGetScope = "trading-review:ledger:revision:read"
const LedgerRevisionListScope = "trading-review:ledger:revisions:list"
const ImportAudience = "refinvest:trading-review:import:v1"
const AnalysisAudience = "refinvest:trading-review:analysis:v1"
const LedgerAudience = "refinvest:trading-review:ledger:v1"
const AccountBookWriteAudience = "refinvest:trading-review:account-book:v1"

func (p Profile) Valid() bool {
	return p == MetadataProfile || p == AccountListProfile || p == BookListProfile ||
		p == ImportSessionGetProfile || p == ImportSessionListProfile || p.IsLedger() || p.IsAnalysis() || p.IsWrite()
}

// IsLedger reports an ADR-103 read.
func (p Profile) IsLedger() bool {
	return p == LedgerRevisionGetProfile || p == LedgerRevisionListProfile
}

// IsAnalysis reports an ADR-102 or ADR-106 to ADR-108 operation.
func (p Profile) IsAnalysis() bool {
	return p == AnalysisAdmitProfile || p == AnalysisRunGetProfile || p == AnalysisRunListProfile ||
		p == AnalysisReviewGetProfile || p == AnalysisMetricGetProfile ||
		p == AnalysisUnitListProfile || p == AnalysisUnitGetProfile ||
		p == AnalysisUnitEvidenceGetProfile || p == AnalysisPairListProfile
}

func (p Profile) IsWrite() bool {
	return p == AccountCreateProfile || p == BookCreateProfile || p == BookDeleteProfile || p == AccountDeleteProfile ||
		p == ImportCreateProfile || p == ImportArtifactUploadProfile || p == ImportArtifactDeleteProfile ||
		p == ImportValidateProfile || p == ImportRetryProfile || p == ImportSessionDeleteProfile || p == AnalysisAdmitProfile
}

func (p Profile) Audience() string {
	if !p.Valid() {
		return ""
	}
	if p.IsAnalysis() {
		return AnalysisAudience
	}
	if p.IsLedger() {
		return LedgerAudience
	}
	if p == ImportCreateProfile || p == ImportSessionGetProfile || p == ImportSessionListProfile || p == ImportArtifactUploadProfile ||
		p == ImportArtifactDeleteProfile || p == ImportValidateProfile || p == ImportRetryProfile || p == ImportSessionDeleteProfile {
		return ImportAudience
	}
	if p.IsWrite() {
		return AccountBookWriteAudience
	}
	return Audience
}

func (p Profile) Scope() string {
	switch p {
	case MetadataProfile:
		return Scope
	case AccountListProfile:
		return AccountListScope
	case BookListProfile:
		return BookListScope
	case AccountCreateProfile:
		return AccountCreateScope
	case BookCreateProfile:
		return BookCreateScope
	case BookDeleteProfile:
		return BookDeleteScope
	case AccountDeleteProfile:
		return AccountDeleteScope
	case ImportCreateProfile:
		return ImportCreateScope
	case ImportSessionGetProfile:
		return ImportSessionGetScope
	case ImportSessionListProfile:
		return ImportSessionListScope
	case ImportArtifactUploadProfile:
		return ImportArtifactUploadScope
	case ImportArtifactDeleteProfile:
		return ImportArtifactDeleteScope
	case ImportValidateProfile:
		return ImportValidateScope
	case ImportRetryProfile:
		return ImportRetryScope
	case ImportSessionDeleteProfile:
		return ImportSessionDeleteScope
	case LedgerRevisionGetProfile:
		return LedgerRevisionGetScope
	case LedgerRevisionListProfile:
		return LedgerRevisionListScope
	case AnalysisAdmitProfile:
		return AnalysisAdmitScope
	case AnalysisRunGetProfile:
		return AnalysisRunGetScope
	case AnalysisRunListProfile:
		return AnalysisRunListScope
	case AnalysisReviewGetProfile:
		return AnalysisReviewGetScope
	case AnalysisMetricGetProfile:
		return AnalysisMetricGetScope
	case AnalysisUnitListProfile:
		return AnalysisUnitListScope
	case AnalysisUnitGetProfile:
		return AnalysisUnitGetScope
	case AnalysisUnitEvidenceGetProfile:
		return AnalysisUnitEvidenceGetScope
	case AnalysisPairListProfile:
		return AnalysisPairListScope
	default:
		return ""
	}
}
