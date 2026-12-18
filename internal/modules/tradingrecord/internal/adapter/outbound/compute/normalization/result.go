package normalization

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/compute"
)

var _ compute.NormalizationResults = (*Client)(nil)

const (
	resultMediaType = "application/vnd.refinvest.trading-normalization+json"
	// A payload transfer is bounded by the caller's context, not by the short call timeout.
	downloadTimeouts = 20
)

// Result reads the descriptor of a completed job.
func (c *Client) Result(ctx context.Context, jobID string) compute.ResultLookup {
	call, cancel := context.WithTimeout(ctx, c.http.Timeout)
	defer cancel()

	request, ok := c.authorized(call, http.MethodGet, jobPath+url.PathEscape(jobID)+"/result", nil)
	if !ok || jobID == "" {
		return retryResult()
	}
	response, err := c.http.Do(request)
	if err != nil {
		return retryResult()
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusOK:
		return descriptor(response)
	case http.StatusUnauthorized, http.StatusForbidden:
		return refusedResult(domain.InternalError)
	case http.StatusNotFound, http.StatusConflict:
		return refusedResult(domain.ResultNotAvailable)
	}
	return retryResult()
}

func descriptor(response *http.Response) compute.ResultLookup {
	var reply struct {
		TransportMode      string          `json:"transportMode"`
		MediaType          string          `json:"mediaType"`
		JobID              string          `json:"jobId"`
		LogicalJobID       string          `json:"coreLogicalJobId"`
		RunID              string          `json:"coreNormalizationRunId"`
		PayloadID          string          `json:"payloadId"`
		ByteSize           int64           `json:"byteSize"`
		PayloadSHA256      string          `json:"payloadSha256"`
		AttemptToken       string          `json:"attemptToken"`
		DeletionGeneration int64           `json:"deletionGeneration"`
		InputSetHash       string          `json:"inputSetHash"`
		HashSpecification  string          `json:"hashSpecificationVersion"`
		TargetVersionSet   json.RawMessage `json:"targetVersionSet"`
		SchemaVersion      string          `json:"resultSchemaVersion"`
		ResultHashVersion  string          `json:"resultHashSpecificationVersion"`
		Counts             json.RawMessage `json:"counts"`
		SectionDigests     json.RawMessage `json:"sectionDigests"`
		ManifestHash       string          `json:"reconciliationManifestHash"`
		ResultHash         string          `json:"resultHash"`
		ExpiresAt          time.Time       `json:"expiresAt"`
		PolicyVersion      string          `json:"resultDeliveryPolicyVersion"`
		ContentEncoding    string          `json:"contentEncoding"`
	}
	if !decodeLimited(response, maxStatusBytes, &reply) || reply.TransportMode != "SINGLE_RESOURCE" ||
		reply.MediaType != resultMediaType || reply.PayloadID == "" || len(reply.PayloadID) > 160 ||
		reply.ExpiresAt.IsZero() {
		return refusedResult(domain.SchemaUnsupported)
	}
	return compute.ResultLookup{Outcome: compute.ResultFound, Descriptor: compute.ResultDescriptor{
		JobID: reply.JobID, LogicalJobID: reply.LogicalJobID, RunID: reply.RunID, PayloadID: reply.PayloadID,
		ByteSize: reply.ByteSize, PayloadSHA256: reply.PayloadSHA256, AttemptToken: reply.AttemptToken,
		DeletionGeneration: reply.DeletionGeneration, InputSetHash: reply.InputSetHash,
		HashSpecification: reply.HashSpecification, TargetVersionSet: reply.TargetVersionSet,
		ResultSchemaVersion: reply.SchemaVersion, ResultHashSpecification: reply.ResultHashVersion,
		Counts: reply.Counts, SectionDigests: reply.SectionDigests, ReconciliationManifestHash: reply.ManifestHash,
		ResultHash: reply.ResultHash, ExpiresAt: reply.ExpiresAt, DeliveryPolicyVersion: reply.PolicyVersion,
		ContentEncoding: reply.ContentEncoding,
	}}
}

// Download fetches the fixed payload endpoint; no URL from a reply is followed. The bytes are never decompressed.
func (c *Client) Download(ctx context.Context, download compute.ResultDownload, sink io.Writer) compute.Downloaded {
	call, cancel := context.WithTimeout(ctx, downloadTimeouts*c.http.Timeout)
	defer cancel()

	request, ok := c.authorized(call, http.MethodGet,
		"/trading-review/terminal-payloads/"+url.PathEscape(download.PayloadID), nil)
	if !ok {
		return compute.Downloaded{Code: domain.TemporaryFailure}
	}
	request.Header.Set("Accept", resultMediaType)
	request.Header.Set("Accept-Encoding", "identity")

	transfer := *c.http
	transfer.Timeout = 0
	response, err := transfer.Do(request)
	if err != nil {
		return compute.Downloaded{Code: domain.TemporaryFailure}
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return compute.Downloaded{Code: domain.InternalError}
	case http.StatusNotFound:
		return compute.Downloaded{Code: domain.ResultNotAvailable}
	default:
		return compute.Downloaded{Code: domain.TemporaryFailure}
	}

	if encoding := response.Header.Get("Content-Encoding"); encoding != "" && !strings.EqualFold(encoding, "identity") {
		return compute.Downloaded{Code: domain.EncodingUnsupported}
	}
	mediaType, parameters, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	charset := parameters["charset"]
	if err != nil || mediaType != resultMediaType || charset != "" && !strings.EqualFold(charset, "utf-8") {
		return compute.Downloaded{Code: domain.SchemaUnsupported}
	}
	if response.ContentLength > download.Maximum {
		return compute.Downloaded{Code: domain.PayloadLimitExceeded}
	}
	if response.ContentLength >= 0 && response.ContentLength != download.Size {
		return compute.Downloaded{Code: domain.PayloadLengthMismatch}
	}
	return transferEntity(response.Body, download, sink)
}

// transferEntity counts and hashes every byte and stops at the first byte beyond the declared length.
func transferEntity(body io.Reader, download compute.ResultDownload, sink io.Writer) compute.Downloaded {
	limit := min(download.Size, download.Maximum)
	digest := sha256.New()
	buffer := make([]byte, 32*1024)
	total := int64(0)
	for {
		n, err := body.Read(buffer)
		if total += int64(n); total > limit {
			if total > download.Maximum {
				return compute.Downloaded{Code: domain.PayloadLimitExceeded}
			}
			return compute.Downloaded{Code: domain.PayloadLengthMismatch}
		}
		digest.Write(buffer[:n])
		if _, writeErr := sink.Write(buffer[:n]); writeErr != nil {
			// A full or failing local disk is our problem, not a payload fault.
			return compute.Downloaded{Code: domain.TemporaryFailure}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return compute.Downloaded{Code: domain.PayloadStreamAborted}
		}
	}
	if total != download.Size {
		return compute.Downloaded{Code: domain.PayloadLengthMismatch}
	}
	return compute.Downloaded{Size: total, SHA256: hex.EncodeToString(digest.Sum(nil))}
}

func retryResult() compute.ResultLookup {
	return compute.ResultLookup{Outcome: compute.ResultRetry, Code: domain.TemporaryFailure}
}

func refusedResult(code string) compute.ResultLookup {
	return compute.ResultLookup{Outcome: compute.ResultRefused, Code: code}
}
