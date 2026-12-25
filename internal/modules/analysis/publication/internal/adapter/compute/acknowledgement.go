package compute

import (
	"context"
	"net/http"
	"strings"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/port"
)

// Acknowledgements of every kind of job share one operation, which is not below jobsPath.
const (
	acknowledgementsPath = "/trading-review/jobs/"
	acknowledgement      = "/acknowledgement"
)

// Acknowledge sends once. Compute takes a repetition of the same body as done.
func (c *Client) Acknowledge(ctx context.Context, delivery port.Delivery) port.Reply {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	response, ok := c.send(ctx, http.MethodPost, acknowledgementsPath, delivery.JobID, acknowledgement,
		strings.NewReader(delivery.Body), map[string]string{
			"Accept": "application/json", "Content-Type": "application/json", "Idempotency-Key": delivery.Key,
		})
	if !ok {
		return port.ReplyUnavailable
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusNoContent:
		return port.ReplyAccepted
	case http.StatusConflict:
		return port.ReplyConflict
	case http.StatusGone:
		return port.ReplyMissing
	case http.StatusNotFound:
		switch errorCode(response) {
		case "":
			return port.ReplyNoRoute
		case codeJobNotFound:
			return c.unacknowledged(ctx, delivery.JobID)
		}
		return port.ReplyMissing
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusMethodNotAllowed:
		return port.ReplyRefused
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return port.ReplyInvalid
	default:
		return port.ReplyUnavailable
	}
}

// unacknowledged judges a JOB_NOT_FOUND about an acknowledgement.
func (c *Client) unacknowledged(ctx context.Context, jobID string) port.Reply {
	served, known := c.serves(ctx, acknowledgementsPath, jobID, acknowledgement)
	switch {
	case !known:
		return port.ReplyUnavailable
	case !served:
		return port.ReplyNoRoute
	default:
		return port.ReplyMissing
	}
}
