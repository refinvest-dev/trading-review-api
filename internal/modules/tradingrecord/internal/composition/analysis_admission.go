package composition

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"

// NewAnalysisAccess prepares a gate that admits only the Analysis operations.
func NewAnalysisAccess(o OwnerAdmissionOptions) (owneradmission.AnalysisAccess, func(), error) {
	o.Analysis = true

	gate, close, err := prepareOwnerAdmission(o)
	if err != nil {
		return owneradmission.AnalysisAccess{}, nil, err
	}

	return gate.Analysis(), close, nil
}
