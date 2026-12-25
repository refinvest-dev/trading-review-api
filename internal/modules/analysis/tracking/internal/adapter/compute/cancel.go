package compute

import (
	"context"
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/port"
)

// Cancel asks once. Compute answers a job that already ended the same way as one it stopped.
func (c *Client) Cancel(ctx context.Context, jobID, key string) port.Outcome {
	outcome := port.Unavailable
	c.call(ctx, http.MethodPost, jobID, cancellation, key, nil, func(response *http.Response) {
		outcome = classifyCancellation(response, jobID)
	})
	if outcome == port.NotFound {
		outcome = c.missing(ctx, jobID)
	}

	return outcome
}

func classifyCancellation(response *http.Response, jobID string) port.Outcome {
	switch response.StatusCode {
	case http.StatusAccepted, http.StatusOK:
		var job struct {
			JobID string `json:"jobId"`
		}
		if decode(response, &job) && job.JobID == jobID {
			return port.Answered
		}

		return port.Unavailable
	case http.StatusNotFound:
		return notFound(response)
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusMethodNotAllowed:
		return port.Refused
	default:
		return port.Unavailable
	}
}
