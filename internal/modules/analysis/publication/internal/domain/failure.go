// Package domain judges the descriptor and the payload of a completed Analytics job (D14-3 and D14-4). It never
// corrects a value it received.
package domain

import "errors"

// The public failure codes a received result can close its Run with.
const (
	CodeInternal            = "INTERNAL_ERROR"
	CodeVersionPin          = "RESULT_VERSION_PIN_MISMATCH"
	CodeSchema              = "RESULT_SCHEMA_UNSUPPORTED"
	CodeEncoding            = "RESULT_CONTENT_ENCODING_UNSUPPORTED"
	CodePayloadLimit        = "RESULT_PAYLOAD_LIMIT_EXCEEDED"
	CodePayloadLength       = "RESULT_PAYLOAD_LENGTH_MISMATCH"
	CodePayloadHash         = "RESULT_TRANSPORT_HASH_MISMATCH"
	CodePayloadExpired      = "RESULT_PAYLOAD_EXPIRED"
	CodePayloadParse        = "RESULT_PAYLOAD_PARSE_FAILED"
	CodeCount               = "RESULT_COUNT_MISMATCH"
	CodeResultHash          = "RESULT_HASH_MISMATCH"
	CodeSectionHash         = "RESULT_SECTION_HASH_MISMATCH"
	CodeEvidenceReference   = "EVIDENCE_REFERENCE_INVALID"
	CodeResultItemDuplicate = "RESULT_ITEM_CONFLICT"
)

// Rejection is a result that must not be published.
type Rejection struct{ Code string }

func (r Rejection) Error() string { return "analysis result rejected: " + r.Code }

// RejectionCode returns the code of a Rejection in err, or an empty string.
func RejectionCode(err error) string {
	var rejection Rejection
	if errors.As(err, &rejection) {
		return rejection.Code
	}

	return ""
}
