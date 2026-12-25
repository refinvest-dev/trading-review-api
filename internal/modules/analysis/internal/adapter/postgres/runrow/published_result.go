package runrow

import "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"

// PublishedResults selects the published results of the Runs in $1, for ScanPublishedResult. A stage that is
// not published yet is not a result.
const PublishedResults = `
SELECT run_id,result_id,result_hash,evidence_hash FROM trading_analysis_results
WHERE run_id=ANY($1::bigint[]) AND status='PUBLISHED'`

// ScanPublishedResult reads one row like Scan and does not validate it.
func ScanPublishedResult(scan func(destinations ...any) error) (runID int64, result domain.PublishedResult, err error) {
	err = scan(&runID, &result.ID, &result.ResultHash, &result.EvidenceHash)

	return runID, result, err
}
