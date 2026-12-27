package delegation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/delegation"
)

const analysisAudience = "refinvest:trading-review:analysis:v1"

func TestAnalysisOperationsNeedTheirOwnScopeAndCallerFlag(t *testing.T) {
	scopes := []string{
		"trading-review:analysis:admit", "trading-review:analysis:run:read", "trading-review:analysis:runs:list",
		"trading-review:analysis:review:read", "trading-review:analysis:metric:read",
		"trading-review:analysis:review-units:list", "trading-review:analysis:review-unit:read",
		"trading-review:analysis:metric-pairs:list", "trading-review:analysis:review-unit-evidence:read",
	}
	allow := []func(*delegation.Caller){
		func(c *delegation.Caller) { c.AdmitAnalysisAllowed = true },
		func(c *delegation.Caller) { c.GetAnalysisRunAllowed = true },
		func(c *delegation.Caller) { c.ListAnalysisRunsAllowed = true },
		func(c *delegation.Caller) { c.GetAnalysisReviewAllowed = true },
		func(c *delegation.Caller) { c.GetAnalysisMetricAllowed = true },
		func(c *delegation.Caller) { c.ListAnalysisUnitsAllowed = true },
		func(c *delegation.Caller) { c.GetAnalysisUnitAllowed = true },
		func(c *delegation.Caller) { c.ListAnalysisPairsAllowed = true },
		func(c *delegation.Caller) { c.GetAnalysisUnitEvidenceAllowed = true },
	}
	operations := func(access owneradmission.AnalysisAccess) []owneradmission.Authorize {
		return []owneradmission.Authorize{
			access.Admit, access.GetRun, access.ListRuns, access.GetReview, access.GetMetric,
			access.ListUnits, access.GetUnit, access.ListPairs, access.GetUnitEvidence,
		}
	}

	for allowed := range scopes {
		calls := 0
		o := options(t, &calls)
		o.Analysis = true
		allow[allowed](&o.Callers[0])
		gate, err := delegation.New(o)
		if err != nil {
			t.Fatal(err)
		}

		for operation, authorize := range operations(gate.Analysis()) {
			for scoped, scope := range scopes {
				request := owneradmission.Request{ServiceCredential: credential, Delegation: token(t, func(c jwt.MapClaims) {
					c["aud"], c["scope"] = analysisAudience, scope
				})}
				var member owneradmission.Member
				err := authorize(context.Background(), request, func(_ context.Context, got owneradmission.Member) error {
					member = got
					return nil
				})

				switch {
				case operation != scoped:
					if !errors.Is(err, owneradmission.ErrDelegation) || member.ID != "" {
						t.Fatal("another scope passed", operation, scoped, err)
					}
				case operation != allowed:
					if !errors.Is(err, owneradmission.ErrForbidden) || member.ID != "" {
						t.Fatal("a caller without the flag passed", operation, err)
					}
				default:
					if err != nil || member.ID != "9007199254740993" || member.Revision != 1 {
						t.Fatal("admitted caller", member, err)
					}
				}
			}
		}
	}
}

func TestAnalysisFlagsNeedTheAnalysisOperationsAndCore(t *testing.T) {
	for _, allow := range []func(*delegation.Caller){
		func(c *delegation.Caller) { c.AdmitAnalysisAllowed = true },
		func(c *delegation.Caller) { c.GetAnalysisReviewAllowed = true },
		func(c *delegation.Caller) { c.GetAnalysisMetricAllowed = true },
		func(c *delegation.Caller) { c.ListAnalysisUnitsAllowed = true },
		func(c *delegation.Caller) { c.GetAnalysisUnitAllowed = true },
		func(c *delegation.Caller) { c.ListAnalysisPairsAllowed = true },
		func(c *delegation.Caller) { c.GetAnalysisUnitEvidenceAllowed = true },
	} {
		calls := 0
		o := options(t, &calls)
		allow(&o.Callers[0])
		if _, err := delegation.New(o); !errors.Is(err, owneradmission.ErrConfig) {
			t.Fatal("flag without the operations", err)
		}
		o.Analysis = true
		o.Callers[0].ID = "gateway"
		if _, err := delegation.New(o); !errors.Is(err, owneradmission.ErrConfig) {
			t.Fatal("another caller", err)
		}
	}
}

// What the operation answered is kept: a refusal of the use case is not turned into an authority one.
func TestAnalysisOperationErrorPassesThrough(t *testing.T) {
	calls := 0
	o := options(t, &calls)
	o.Analysis = true
	o.Callers[0].GetAnalysisRunAllowed = true
	gate, err := delegation.New(o)
	if err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused by the use case")
	err = gate.Analysis().GetRun(context.Background(), owneradmission.Request{
		ServiceCredential: credential, Delegation: token(t, func(c jwt.MapClaims) {
			c["aud"], c["scope"] = analysisAudience, "trading-review:analysis:run:read"
		}),
	}, func(context.Context, owneradmission.Member) error { return refused })
	if !errors.Is(err, refused) {
		t.Fatal(err)
	}
}
