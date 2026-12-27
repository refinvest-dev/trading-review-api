package delegation

import (
	"context"
	"strconv"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

// Analysis admits the ADR-102 and ADR-106 to ADR-108 operations, whose use cases belong to the Analysis module.
func (g *Gate) Analysis() owneradmission.AnalysisAccess {
	return owneradmission.AnalysisAccess{
		Admit:     g.authorize(authority.AnalysisAdmitProfile),
		GetRun:    g.authorize(authority.AnalysisRunGetProfile),
		ListRuns:  g.authorize(authority.AnalysisRunListProfile),
		GetReview: g.authorize(authority.AnalysisReviewGetProfile),
		GetMetric: g.authorize(authority.AnalysisMetricGetProfile),
		ListUnits: g.authorize(authority.AnalysisUnitListProfile),
		GetUnit:   g.authorize(authority.AnalysisUnitGetProfile),
		ListPairs: g.authorize(authority.AnalysisPairListProfile),

		GetUnitEvidence: g.authorize(authority.AnalysisUnitEvidenceGetProfile),
	}
}

func (g *Gate) authorize(profile authority.Profile) owneradmission.Authorize {
	return func(
		ctx context.Context, request owneradmission.Request, run func(context.Context, owneradmission.Member) error,
	) error {
		return g.runWithDecision(ctx, request, profile, func(ctx context.Context, decision authority.Decision) error {
			if run == nil {
				return owneradmission.ErrUnavailable
			}

			revision, err := strconv.ParseInt(decision.PolicyRevision, 10, 64)
			if err != nil {
				return owneradmission.ErrAuthorityUnavailable
			}

			return run(ctx, owneradmission.Member{ID: decision.MemberID, Revision: revision})
		})
	}
}
