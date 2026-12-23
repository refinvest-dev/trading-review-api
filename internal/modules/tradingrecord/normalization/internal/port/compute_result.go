package port

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
)

type ResultOutcome int

const (
	// ResultRetry covers lost and temporary replies.
	ResultRetry ResultOutcome = iota
	ResultFound
	// ResultRefused means the reply can never become acceptable.
	ResultRefused
)

// ResultDescriptor describes one terminal payload. It is compared with the Run before anything is downloaded.
type ResultDescriptor struct {
	JobID, LogicalJobID, RunID, PayloadID        string
	ByteSize                                     int64
	PayloadSHA256, AttemptToken                  string
	DeletionGeneration                           int64
	InputSetHash, HashSpecification              string
	TargetVersionSet                             json.RawMessage
	ResultSchemaVersion, ResultHashSpecification string
	Counts, SectionDigests                       json.RawMessage
	ReconciliationManifestHash, ResultHash       string
	DeliveryPolicyVersion, ContentEncoding       string
	ExpiresAt                                    time.Time
}

type ResultLookup struct {
	Outcome ResultOutcome
	// Code explains a retry or a refusal.
	Code       string
	Descriptor ResultDescriptor
}

// ResultDownload asks for the whole payload. Size is the declared length and Maximum the Run's pinned limit.
type ResultDownload struct {
	PayloadID     string
	Size, Maximum int64
}

// Downloaded is the outcome of one full transfer. Code is empty when every byte arrived within the limits.
type Downloaded struct {
	Code   string
	Size   int64
	SHA256 string
}

type NormalizationResults interface {
	Result(ctx context.Context, jobID string) ResultLookup
	// Download copies the response entity bytes unchanged into sink.
	Download(ctx context.Context, download ResultDownload, sink io.Writer) Downloaded
	// Read parses an authenticated payload, passing collection members to accept one at a time, and returns the
	// remaining document with those collections emptied. The pinned pair decides whether the supplement is staged.
	Read(payload io.Reader, pin normalizationrun.ResultPin, accept func(section string, value any) error) (map[string]any, error)
}
