package delegation

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

const (
	coreCaller = "core-api"

	anyCaller = false
	coreOnly  = true
)

// permission connects one operation to the caller flag that opens it.
type permission struct {
	profile  authority.Profile
	coreOnly bool
	granted  func(Caller) bool
	served   func(Options) bool
}

// permissions lists every operation of the gate. An operation missing here is refused to every caller.
var permissions = []permission{
	{authority.MetadataProfile, anyCaller, func(c Caller) bool { return c.ReadAllowed }, func(o Options) bool { return o.Account != nil }},
	{authority.AccountListProfile, anyCaller, func(c Caller) bool { return c.ListAccountsAllowed }, func(o Options) bool { return o.ListAccounts != nil }},
	{authority.BookListProfile, anyCaller, func(c Caller) bool { return c.ListBooksAllowed }, func(o Options) bool { return o.ListBooks != nil }},
	{authority.AccountCreateProfile, coreOnly, func(c Caller) bool { return c.CreateAccountAllowed }, func(o Options) bool { return o.CreateAccount != nil }},
	{authority.BookCreateProfile, coreOnly, func(c Caller) bool { return c.CreateBookAllowed }, func(o Options) bool { return o.CreateBook != nil }},
	{authority.BookDeleteProfile, coreOnly, func(c Caller) bool { return c.DeleteBookAllowed }, func(o Options) bool { return o.DeleteBook != nil }},
	{authority.AccountDeleteProfile, coreOnly, func(c Caller) bool { return c.DeleteAccountAllowed }, func(o Options) bool { return o.DeleteAccount != nil }},
	{authority.ImportArtifactDeleteProfile, coreOnly, func(c Caller) bool { return c.DeleteArtifactAllowed }, func(o Options) bool { return o.DeleteArtifact != nil }},
	{authority.ImportSessionDeleteProfile, coreOnly, func(c Caller) bool { return c.DeleteImportSessionAllowed }, func(o Options) bool { return o.DeleteImportSession != nil }},
	{authority.ImportCreateProfile, coreOnly, func(c Caller) bool { return c.CreateImportAllowed }, func(o Options) bool { return o.CreateImport != nil }},
	{authority.ImportValidateProfile, coreOnly, func(c Caller) bool { return c.ValidateImportAllowed }, func(o Options) bool { return o.ValidateImport != nil }},
	{authority.ImportRetryProfile, coreOnly, func(c Caller) bool { return c.RetryImportAllowed }, func(o Options) bool { return o.RetryImport != nil }},
	{authority.ImportSessionGetProfile, coreOnly, func(c Caller) bool { return c.GetImportSessionAllowed }, func(o Options) bool { return o.GetImportSession != nil }},
	{authority.ImportSessionListProfile, coreOnly, func(c Caller) bool { return c.ListImportSessionsAllowed }, func(o Options) bool { return o.ListImportSessions != nil }},
	{authority.ImportArtifactUploadProfile, coreOnly, func(c Caller) bool { return c.UploadArtifactAllowed }, func(o Options) bool { return o.UploadArtifact != nil }},
	{authority.LedgerRevisionGetProfile, coreOnly, func(c Caller) bool { return c.GetLedgerRevisionAllowed }, func(o Options) bool { return o.GetLedgerRevision != nil }},
	{authority.LedgerRevisionListProfile, coreOnly, func(c Caller) bool { return c.ListLedgerRevisionsAllowed }, func(o Options) bool { return o.ListLedgerRevisions != nil }},
	{authority.AnalysisAdmitProfile, coreOnly, func(c Caller) bool { return c.AdmitAnalysisAllowed }, servesAnalysis},
	{authority.AnalysisRunGetProfile, coreOnly, func(c Caller) bool { return c.GetAnalysisRunAllowed }, servesAnalysis},
	{authority.AnalysisRunListProfile, coreOnly, func(c Caller) bool { return c.ListAnalysisRunsAllowed }, servesAnalysis},
	{authority.AnalysisReviewGetProfile, coreOnly, func(c Caller) bool { return c.GetAnalysisReviewAllowed }, servesAnalysis},
	{authority.AnalysisMetricGetProfile, coreOnly, func(c Caller) bool { return c.GetAnalysisMetricAllowed }, servesAnalysis},
	{authority.AnalysisUnitListProfile, coreOnly, func(c Caller) bool { return c.ListAnalysisUnitsAllowed }, servesAnalysis},
	{authority.AnalysisUnitGetProfile, coreOnly, func(c Caller) bool { return c.GetAnalysisUnitAllowed }, servesAnalysis},
	{authority.AnalysisUnitEvidenceGetProfile, coreOnly, func(c Caller) bool { return c.GetAnalysisUnitEvidenceAllowed }, servesAnalysis},
	{authority.AnalysisPairListProfile, coreOnly, func(c Caller) bool { return c.ListAnalysisPairsAllowed }, servesAnalysis},
}

func servesAnalysis(o Options) bool { return o.Analysis }

func servesOperation(o Options) bool {
	for _, p := range permissions {
		if p.served(o) {
			return true
		}
	}
	return false
}

// allowedOperations rejects a permission that the caller may not hold or that no use case serves.
func allowedOperations(caller Caller, o Options) (map[authority.Profile]bool, error) {
	allowed := make(map[authority.Profile]bool)
	for _, p := range permissions {
		if !p.granted(caller) {
			continue
		}
		if p.coreOnly && caller.ID != coreCaller {
			return nil, owneradmission.ErrConfig
		}
		// ReadAllowed may stay set without the metadata reads, which then answer unavailable.
		if !p.served(o) && p.profile != authority.MetadataProfile {
			return nil, owneradmission.ErrConfig
		}
		allowed[p.profile] = true
	}
	return allowed, nil
}
