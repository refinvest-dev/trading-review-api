package domain

import (
	"strconv"
	"time"

	analysis "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

// liveDeletionGeneration is the execution fence of a Run that no deletion blocks (ADR-105 C1).
const liveDeletionGeneration int64 = 0

// Descriptor is the terminal result descriptor of a completed job.
type Descriptor struct {
	JobID                  string
	LogicalJobID           string
	RunID                  string
	PayloadID              string
	TransportMode          string
	DeliveryPolicyVersion  string
	MediaType              string
	ContentEncoding        string
	ByteSize               int64
	PayloadSHA256          string
	AttemptToken           string
	DeletionGeneration     int64
	InputHash              string
	InputHashSpecification string
	ConfigHash             string
	// VersionSet is the JSON of the target VersionSet.
	VersionSet              []byte
	ResultSchemaVersion     string
	ResultHashSpecification string
	// Counts and SectionDigests are decoded JSON.
	Counts         any
	SectionDigests any
	EvidenceHash   string
	ResultHash     string
	ExpiresAt      time.Time
}

// Expected is what is stored for the Run whose result is received.
type Expected struct {
	RunID           int64
	JobID           string
	InputHash       string
	ConfigHash      string
	VersionSet      analysis.VersionSet
	AttemptToken    string
	PayloadID       string
	ResultHash      string
	MaxPayloadBytes int64
}

// Judgement is what a descriptor may be used for.
type Judgement struct {
	// Code closes the Run. It is empty for a descriptor whose payload may be read.
	Code string
	// Stale is the result of another attempt or deletion generation. It must not be published.
	Stale bool
}

// Judge compares the descriptor before a byte of the payload is read. Its order is the one of D14-3. The expiry
// needs a clock and is judged by the caller.
func (e Expected) Judge(d Descriptor) Judgement {
	runID := strconv.FormatInt(e.RunID, 10)
	switch {
	case d.JobID != e.JobID || d.LogicalJobID != runID || d.RunID != runID || d.InputHash != e.InputHash ||
		d.InputHashSpecification != analysis.InputHashSpecification || d.ConfigHash != e.ConfigHash:
		return Judgement{Code: CodeInternal}
	case !e.pinned(d.VersionSet):
		return Judgement{Code: CodeVersionPin}
	case d.AttemptToken != e.AttemptToken || d.DeletionGeneration != liveDeletionGeneration:
		return Judgement{Stale: true}
	case d.PayloadID != e.PayloadID || d.ResultHash != e.ResultHash:
		return Judgement{Code: CodeInternal}
	case d.ResultSchemaVersion != analysis.ResultSchemaVersion ||
		d.ResultHashSpecification != analysis.ResultHashSpecification:
		return Judgement{Code: CodeVersionPin}
	case d.DeliveryPolicyVersion != analysis.ResultDeliveryPolicy || d.TransportMode != analysis.ResultTransportMode ||
		d.MediaType != analysis.ResultMediaType:
		return Judgement{Code: CodeSchema}
	case d.ContentEncoding != analysis.ResultContentEncoding:
		return Judgement{Code: CodeEncoding}
	case d.ByteSize > e.MaxPayloadBytes:
		return Judgement{Code: CodePayloadLimit}
	case d.ByteSize < 1 || !analysis.IsSHA256(d.PayloadSHA256) || !analysis.IsSHA256(d.EvidenceHash) ||
		d.ExpiresAt.IsZero():
		return Judgement{Code: CodeSchema}
	}

	return Judgement{}
}

// pinned compares the content of the sets: Compute does not keep the bytes of what it was sent.
func (e Expected) pinned(raw []byte) bool {
	set, err := analysis.ParseVersionSet(raw)
	if err != nil {
		return false
	}

	return sameJSON(set.Wire(), e.VersionSet.Wire())
}

func sameJSON(a, b any) bool {
	left, leftErr := canonicaljson.Marshal(a)
	right, rightErr := canonicaljson.Marshal(b)

	return leftErr == nil && rightErr == nil && string(left) == string(right)
}
