package normalization

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/compute"
)

var _ compute.NormalizationAcknowledger = (*Client)(nil)

type ackBody struct {
	CoreAggregateID           string `json:"coreAggregateId"`
	PayloadID                 string `json:"payloadId"`
	PayloadSHA256             string `json:"payloadSha256"`
	TerminalResultHash        string `json:"terminalResultHash"`
	AttemptToken              string `json:"attemptToken"`
	DeletionGeneration        int64  `json:"deletionGeneration"`
	Disposition               string `json:"disposition"`
	PersistedAt               string `json:"persistedAt,omitempty"`
	DiscardedAt               string `json:"discardedAt,omitempty"`
	CurrentDeletionGeneration *int64 `json:"currentDeletionGeneration,omitempty"`
}

func (c *Client) Acknowledge(ctx context.Context, ack compute.NormalizationAck) (compute.AckOutcome, string) {
	call, cancel := context.WithTimeout(ctx, c.http.Timeout)
	defer cancel()

	wire := ackBody{
		CoreAggregateID: strconv.FormatInt(ack.SessionID, 10), PayloadID: ack.PayloadID,
		PayloadSHA256: ack.PayloadSHA256, TerminalResultHash: ack.ResultHash, AttemptToken: ack.AttemptToken,
		DeletionGeneration: ack.DeletionGeneration, Disposition: ack.Disposition,
	}
	recorded := ack.RecordedAt.UTC().Format(time.RFC3339Nano)
	if ack.Disposition == domain.DiscardedStale {
		wire.DiscardedAt, wire.CurrentDeletionGeneration = recorded, &ack.CurrentDeletionGeneration
	} else {
		wire.PersistedAt = recorded
	}
	body, err := json.Marshal(wire)
	if err != nil {
		return compute.AckRefused, domain.InternalError
	}
	request, ok := c.authorized(call, http.MethodPost,
		"/trading-review/jobs/"+url.PathEscape(ack.JobID)+"/acknowledgement", body)
	if !ok {
		return compute.AckRetry, domain.TemporaryFailure
	}
	request.Header.Set("Idempotency-Key", ack.Key)
	response, err := c.http.Do(request)
	if err != nil {
		return compute.AckRetry, domain.TemporaryFailure
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusNoContent:
		return compute.AckAccepted, ""
	case http.StatusConflict:
		return compute.AckRefused, domain.ResultHashMismatch
	case http.StatusNotFound:
		return compute.AckRefused, domain.ResultNotAvailable
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusUnprocessableEntity:
		return compute.AckRefused, domain.InternalError
	}
	return compute.AckRetry, domain.TemporaryFailure
}
