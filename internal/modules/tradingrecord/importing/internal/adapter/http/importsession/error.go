package importsession

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importretry"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

type errorResponse struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	TraceID   string `json:"traceId"`
	Retryable bool   `json:"retryable"`
}

func writeError(w http.ResponseWriter, r *http.Request, traceID string, err error) {
	if (errors.Is(r.Context().Err(), context.Canceled) && !errors.Is(err, importartifact.ErrBodyDeadline)) ||
		(errors.Is(err, context.Canceled) && !errors.Is(err, command.ErrOutcomeUnknown) && !errors.Is(err, importartifact.ErrOutcomeUnknown) &&
			!errors.Is(err, importvalidate.ErrOutcomeUnknown) && !errors.Is(err, importretry.ErrOutcomeUnknown)) {
		return
	}
	if r.ProtoMajor == 1 && r.Body != nil && r.Body != http.NoBody {
		w.Header().Set("Connection", "close")
	}
	status, code, message, retryable := classification(err)
	data, _ := json.Marshal(errorResponse{Code: code, Message: message, TraceID: traceID, Retryable: retryable})
	w.WriteHeader(status)
	w.Write(data)
}

func classification(err error) (int, string, string, bool) {
	if errors.Is(err, importartifact.ErrOutcomeUnknown) {
		return 503, "UPLOAD_IMPORT_ARTIFACT_OUTCOME_UNKNOWN", "Artifact 업로드 결과를 확인할 수 없습니다. 같은 키와 입력으로 다시 시도해 주세요.", true
	}
	if errors.Is(err, importvalidate.ErrOutcomeUnknown) {
		return 503, "VALIDATE_IMPORT_SESSION_OUTCOME_UNKNOWN", "검증 접수 결과를 확인할 수 없습니다. 같은 키와 입력으로 다시 시도해 주세요.", true
	}
	if errors.Is(err, importretry.ErrOutcomeUnknown) {
		return 503, "RETRY_IMPORT_SESSION_OUTCOME_UNKNOWN", "ImportSession 재시도 접수 결과를 확인할 수 없습니다. 같은 키로 다시 시도해 주세요.", true
	}
	if errors.Is(err, command.ErrOutcomeUnknown) {
		return 503, "CREATE_IMPORT_SESSION_OUTCOME_UNKNOWN", "ImportSession 생성 결과를 확인할 수 없습니다. 같은 키와 입력으로 다시 시도해 주세요.", true
	}
	const generic = "요청을 처리할 수 없습니다."
	for _, mapping := range []struct {
		kind      error
		status    int
		code      string
		retryable bool
	}{
		{context.DeadlineExceeded, 504, "REQUEST_DEADLINE_EXCEEDED", true},
		{owneradmission.ErrService, 401, "SERVICE_AUTHENTICATION_FAILED", false},
		{owneradmission.ErrDelegation, 401, "USER_DELEGATION_INVALID", false},
		{owneradmission.ErrForbidden, 403, "CALLER_NOT_ALLOWED", false},
		{owneradmission.ErrMemberDenied, 403, "MEMBER_ACCESS_DENIED", false},
		{command.ErrAuthorityDenied, 403, "MEMBER_ACCESS_DENIED", false},
		{owneradmission.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE", true},
		{command.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE", true},
		{owneradmission.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE", true},
		{command.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE", true},
		{errKeyInvalid, 400, "IDEMPOTENCY_KEY_INVALID", false},
		{command.ErrInvalidArgument, 400, "REQUEST_INVALID", false},
		{query.ErrInvalidArgument, 400, "REQUEST_INVALID", false},
		{command.ErrNotFound, 404, "RESOURCE_NOT_FOUND", false},
		{command.ErrConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT", false},
		{command.ErrDeleted, 410, "RESOURCE_DELETED", false},
		{command.ErrInvalidSourceTimezone, 422, "SOURCE_TIMEZONE_INVALID", false},
		{command.ErrInvalidReviewTimezone, 422, "REVIEW_TIMEZONE_INVALID", false},
		{errPositionMode, 422, "POSITION_MODE_UNSUPPORTED", false},
		{command.ErrVersionUnavailable, 422, "VERSION_UNAVAILABLE", false},
		{importvalidate.ErrInvalidArgument, 400, "REQUEST_INVALID", false},
		{importvalidate.ErrInvalidKey, 400, "IDEMPOTENCY_KEY_INVALID", false},
		{importvalidate.ErrRequestInvalid, 400, "REQUEST_INVALID", false},
		{importvalidate.ErrAuthorityDenied, 403, "MEMBER_ACCESS_DENIED", false},
		{importvalidate.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE", true},
		{importvalidate.ErrPayloadConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT", false},
		{importvalidate.ErrStateConflict, 409, "RESOURCE_STATE_CONFLICT", false},
		{importvalidate.ErrRoleConflict, 409, "ARTIFACT_ROLE_CONFLICT", false},
		{importretry.ErrIdentityConflict, 409, "ARTIFACT_IDENTITY_CONFLICT", false},
		{importvalidate.ErrConcurrent, 409, "CONCURRENT_MODIFICATION", true},
		{importvalidate.ErrArtifactDeleted, 410, "SOURCE_ARTIFACT_DELETED", false},
		{importvalidate.ErrArtifactExpired, 410, "SOURCE_ARTIFACT_EXPIRED", false},
		{importvalidate.ErrMissingArtifact, 422, "MISSING_REQUIRED_ARTIFACT", false},
		{importvalidate.ErrVersionUnavailable, 422, "VERSION_UNAVAILABLE", false},
		{importartifact.ErrInvalidKey, 400, "IDEMPOTENCY_KEY_INVALID", false},
		{importartifact.ErrInvalidArgument, 400, "REQUEST_INVALID", false},
		{importartifact.ErrUploadRead, 400, "REQUEST_INVALID", false},
		{importartifact.ErrAuthorityDenied, 403, "MEMBER_ACCESS_DENIED", false},
		{importartifact.ErrPayloadConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT", false},
		{importartifact.ErrRoleConflict, 409, "ARTIFACT_ROLE_CONFLICT", false},
		{importartifact.ErrStateConflict, 409, "RESOURCE_STATE_CONFLICT", false},
		{importartifact.ErrScopeChanged, 410, "RESOURCE_DELETED", false},
		{importartifact.ErrArtifactDeleted, 410, "SOURCE_ARTIFACT_DELETED", false},
		{importartifact.ErrTooLarge, 413, "FILE_TOO_LARGE", false},
		{importartifact.ErrUnsupportedMedia, 415, "UNSUPPORTED_MEDIA_TYPE", false},
		{importartifact.ErrChecksum, 422, "CHECKSUM_MISMATCH", false},
		{importartifact.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE", true},
		{importartifact.ErrStorage, 503, "TRADING_REVIEW_UNAVAILABLE", true},
		{importartifact.ErrCandidateClosed, 503, "TRADING_REVIEW_UNAVAILABLE", true},
		{importartifact.ErrBodyDeadline, 504, "REQUEST_DEADLINE_EXCEEDED", true},
	} {
		if errors.Is(err, mapping.kind) {
			return mapping.status, mapping.code, generic, mapping.retryable
		}
	}
	return 500, "INTERNAL_ERROR", generic, false
}
