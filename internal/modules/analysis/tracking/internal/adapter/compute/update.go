package compute

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/port"
)

// The codes of a 409 that a grant update can get.
const (
	codeStale           = "STALE_GRANT_UPDATE"
	codeInputReference  = "INPUT_REFERENCE_EXPIRED"
	codeRunDeleted      = "RUN_DELETED"
	codeKeyConflict     = "IDEMPOTENCY_CONFLICT"
	codeArtifactChanged = "ARTIFACT_IDENTITY_CONFLICT"
)

type reference struct {
	CoreReferenceID string    `json:"coreReferenceId"`
	MediaType       string    `json:"mediaType"`
	ByteSize        int64     `json:"byteSize"`
	SHA256          string    `json:"sha256"`
	AccessURI       string    `json:"accessUri"`
	ExpiresAt       time.Time `json:"expiresAt"`
}

// updateBody is UpdateTradingAnalyticsJobGrantsRequest.
type updateBody struct {
	Mode                   string    `json:"mode"`
	ExpectedGrantRevision  int64     `json:"expectedGrantRevision"`
	ExpectedAttemptToken   string    `json:"expectedAttemptToken"`
	NextAttemptToken       string    `json:"nextAttemptToken"`
	ExpectedInputHash      string    `json:"expectedInputHash"`
	VersionSetHash         string    `json:"versionSetHash"`
	DeletionGeneration     int64     `json:"deletionGeneration"`
	ExpectedRetryCutoffAt  time.Time `json:"expectedRetryCutoffAt"`
	LedgerRevisionContent  reference `json:"ledgerRevisionContent"`
	ReconciliationManifest reference `json:"reconciliationManifest"`
}

// receipt is TradingAnalyticsGrantUpdateReceipt.
type receipt struct {
	JobID         string `json:"jobId"`
	Mode          string `json:"mode"`
	GrantRevision int64  `json:"grantRevision"`
	AttemptToken  string `json:"attemptToken"`
	Attempt       int    `json:"attempt"`
	Status        string `json:"status"`
}

// UpdateGrants sends the update once.
func (c *Client) UpdateGrants(ctx context.Context, update port.GrantUpdate) port.UpdateReply {
	body, err := json.Marshal(updateBody{
		Mode:                   string(update.Mode),
		ExpectedGrantRevision:  update.ExpectedRevision,
		ExpectedAttemptToken:   update.ExpectedToken,
		NextAttemptToken:       update.NextToken,
		ExpectedInputHash:      update.ExpectedInputHash,
		VersionSetHash:         update.VersionSetHash,
		DeletionGeneration:     update.DeletionGeneration,
		ExpectedRetryCutoffAt:  update.RetryCutoffAt.UTC(),
		LedgerRevisionContent:  file(update.Grants.LedgerRevisionContent, update.Grants.ExpiresAt),
		ReconciliationManifest: file(update.Grants.ReconciliationManifest, update.Grants.ExpiresAt),
	})
	if err != nil {
		return port.UpdateReply{Outcome: port.NotSent}
	}

	reply := port.UpdateReply{Outcome: port.Unavailable}
	built := c.call(ctx, http.MethodPost, update.JobID, "/input-grants", update.Key, body,
		func(response *http.Response) { reply = classifyUpdate(response, update) })
	if !built {
		return port.UpdateReply{Outcome: port.NotSent}
	}
	if reply.Outcome == port.NotFound {
		reply.Outcome = c.missing(ctx, update.JobID)
	}

	return reply
}

func file(grant inputgrant.Grant, expires time.Time) reference {
	return reference{
		CoreReferenceID: grant.CoreReferenceID, MediaType: grant.MediaType, ByteSize: grant.ByteSize,
		SHA256: grant.SHA256, AccessURI: grant.AccessURI, ExpiresAt: expires.UTC(),
	}
}

// classifyUpdate follows the response table of D13-5. An answer that proves nothing is Unavailable, and the next
// status tells whether the update was applied.
func classifyUpdate(response *http.Response, update port.GrantUpdate) port.UpdateReply {
	outcome := port.Unavailable
	switch response.StatusCode {
	case http.StatusOK:
		return applied(response, update)
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		if _, ok := errorCode(response); ok {
			outcome = port.Rejected
		}
	case http.StatusConflict:
		code, _ := errorCode(response)
		switch code {
		case codeStale, codeInputReference:
			outcome = port.Stale
		case codeRunDeleted:
			outcome = port.Deleted
		case codeKeyConflict, codeArtifactChanged:
			outcome = port.Rejected
		}
	case http.StatusNotFound:
		outcome = notFound(response)
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusMethodNotAllowed:
		outcome = port.Refused
	}

	return port.UpdateReply{Outcome: outcome}
}

// applied takes a receipt only when it is of exactly this update.
func applied(response *http.Response, update port.GrantUpdate) port.UpdateReply {
	attempt := update.Attempt
	if update.ExpectedToken != update.NextToken {
		attempt++
	}

	var got receipt
	if !decode(response, &got) || got.JobID != update.JobID || got.Mode != string(update.Mode) ||
		got.AttemptToken != update.NextToken || got.Attempt != attempt || got.Attempt > maxAttempts ||
		got.GrantRevision != update.ExpectedRevision+1 || got.Status != "PENDING" {
		return port.UpdateReply{Outcome: port.Unavailable}
	}

	return port.UpdateReply{Outcome: port.Answered, GrantRevision: got.GrantRevision, Attempt: got.Attempt}
}
