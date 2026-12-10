package deletion

import (
	"encoding/json"
	"strconv"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/strictjson"
)

type requestBody struct {
	SessionID        string `json:"coreImportSessionId"`
	SourceGeneration int64  `json:"sourceDeletionGeneration"`
	RequestID        string `json:"deletionRequestId"`
	Generation       int64  `json:"deletionGeneration"`
}

func decode(raw []byte, run string, request requestBody) (bookdelete.NormalizationResult, error) {
	var result bookdelete.NormalizationResult
	fields, err := strictjson.Object(raw, "coreNormalizationRunId", "coreImportSessionId", "sourceDeletionGeneration",
		"deletionRequestId", "deletionGeneration", "state", "verifiedAbsentAt", "retryAfterSeconds")
	if err != nil || len(fields) != 8 {
		return result, bookdelete.ErrNormalizationReceipt
	}
	if text(fields["coreNormalizationRunId"]) != run || text(fields["coreImportSessionId"]) != request.SessionID ||
		text(fields["deletionRequestId"]) != request.RequestID ||
		string(fields["sourceDeletionGeneration"]) != strconv.FormatInt(request.SourceGeneration, 10) ||
		string(fields["deletionGeneration"]) != strconv.FormatInt(request.Generation, 10) {
		return result, bookdelete.ErrNormalizationReceipt
	}

	switch text(fields["state"]) {
	case "ABSENT":
		verified, err := time.Parse(time.RFC3339Nano, text(fields["verifiedAbsentAt"]))
		if err != nil || verified.IsZero() || string(fields["retryAfterSeconds"]) != "null" {
			return result, bookdelete.ErrNormalizationReceipt
		}
		result.VerifiedAbsentAt = verified
	case "PENDING":
		delay, err := strconv.ParseInt(string(fields["retryAfterSeconds"]), 10, 32)
		if err != nil || delay < 1 || delay > 60 || string(fields["verifiedAbsentAt"]) != "null" {
			return result, bookdelete.ErrNormalizationReceipt
		}
		result.RetryAfter = time.Duration(delay) * time.Second
	default:
		return result, bookdelete.ErrNormalizationReceipt
	}
	return result, nil
}

func text(raw json.RawMessage) string {
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return value
}
