package normalizationrun

import (
	"bytes"
	"encoding/json"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/rawartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/versionset"
)

// ArtifactInput is the pinned descriptor of one raw artifact as the Run input stores it.
type ArtifactInput struct {
	ID                 int64
	Role, SHA256       string
	ContentLength      int64
	MediaType, Dialect string
}

// AdmissionInput gathers everything a new Run is pinned to. Nothing here is read from current settings
// except the two startup-validated policies the caller supplies.
type AdmissionInput struct {
	Owner, BookID, SessionID                            int64
	Venue, ProductFamily, SettlementAsset, PositionMode string
	SourceTimezone, ReviewTimezone                      string
	Trade, Position                                     ArtifactInput
	Versions                                            versionset.Versions
	// VersionSetJSON is the Session's stored text, kept verbatim as the Run's target version set.
	VersionSetJSON string
	// InstrumentTermsJSON is the canonical `instruments` array of the terms snapshot the Session was created under.
	InstrumentTermsJSON string
	DataPolicyVersion   string
	ResultPin           ResultPin
	Generation          int64
	Retry               RetryPolicy
	Delivery            DeliveryPolicy
	RunID               string
	DispatchID          string
	AttemptToken        string
	// RetryOfRunID is the failed Run an explicit retry follows, empty for a first admission.
	RetryOfRunID string
	Now          time.Time
}

// Admission is the detached set of values for the Run, its first attempt and its Dispatch.
// The initial state is DISPATCH_PENDING, attempt 1, version 0; execution has not started.
type Admission struct {
	RunID, DispatchID, AttemptToken           string
	RetryOfRunID                              string
	InputFingerprint, LogicalKey, ComputeKey  string
	InputJSON, InputIdentityJSON              string
	TargetVersionSetJSON, InstrumentTermsJSON string
	DataPolicyVersion, RetryPolicyVersion     string
	RetryPolicyJSON, DeliveryPolicyJSON       string
	Generation                                int64
	ResultPin                                 ResultPin
	CreatedAt                                 time.Time
}

func NewAdmission(in AdmissionInput) (Admission, error) {
	if in.Owner <= 0 || in.Generation < 0 || in.Now.IsZero() || in.DataPolicyVersion == "" ||
		!validUUID(in.RunID) || !validUUID(in.DispatchID) || !validUUID(in.AttemptToken) ||
		in.RunID == in.DispatchID || in.RunID == in.AttemptToken || in.DispatchID == in.AttemptToken ||
		in.RetryOfRunID != "" && (!validUUID(in.RetryOfRunID) || in.RetryOfRunID == in.RunID) ||
		in.VersionSetJSON == "" || in.InstrumentTermsJSON == "" {
		return Admission{}, ErrInvalidValue
	}
	if in.Retry.Validate() != nil || in.Delivery.Validate() != nil ||
		!validDescriptor(in.Trade, rawartifact.TradeHistoryRole) || !validDescriptor(in.Position, rawartifact.PositionHistoryRole) {
		return Admission{}, ErrInvalidValue
	}

	identity, err := NewIdentity(IdentityInput{
		BookID: in.BookID, SessionID: in.SessionID,
		Trade:          ArtifactRef{ID: in.Trade.ID, SHA256: in.Trade.SHA256},
		Position:       ArtifactRef{ID: in.Position.ID, SHA256: in.Position.SHA256},
		SourceTimezone: in.SourceTimezone, ReviewTimezone: in.ReviewTimezone,
		Venue: in.Venue, ProductFamily: in.ProductFamily, SettlementAsset: in.SettlementAsset, PositionMode: in.PositionMode,
		Versions: in.Versions,
	})
	if err != nil {
		return Admission{}, err
	}
	logical, err := LogicalKey(in.Owner, identity.InputSetHash(), in.Generation, in.ResultPin)
	if err != nil {
		return Admission{}, err
	}
	compute, err := ComputeKey(in.RunID, logical, in.AttemptToken, identity.VersionSetHash(), in.Generation)
	if err != nil {
		return Admission{}, err
	}
	retryJSON, err := in.Retry.json()
	if err != nil {
		return Admission{}, ErrInvalidValue
	}
	deliveryJSON, err := in.Delivery.json()
	if err != nil {
		return Admission{}, ErrInvalidValue
	}
	input, err := inputJSON(in)
	if err != nil {
		return Admission{}, ErrInvalidValue
	}

	return Admission{
		RunID: in.RunID, DispatchID: in.DispatchID, AttemptToken: in.AttemptToken, RetryOfRunID: in.RetryOfRunID,
		InputFingerprint: identity.InputSetHash(), LogicalKey: logical, ComputeKey: compute,
		InputJSON: input, InputIdentityJSON: identity.CanonicalJSON(),
		TargetVersionSetJSON: in.VersionSetJSON, InstrumentTermsJSON: in.InstrumentTermsJSON,
		DataPolicyVersion: in.DataPolicyVersion, RetryPolicyVersion: in.Retry.Version,
		RetryPolicyJSON: retryJSON, DeliveryPolicyJSON: deliveryJSON,
		Generation: in.Generation, ResultPin: in.ResultPin, CreatedAt: in.Now,
	}, nil
}

func validDescriptor(a ArtifactInput, role string) bool {
	return a.Role == role && a.ID > 0 && a.ContentLength > 0 && lowerSHA(a.SHA256) && a.MediaType != "" && a.Dialect != ""
}

// inputJSON keeps `artifactId` a JSON number: the Raw-only deletion reads it as an integer to find affected Runs.
// The identity JSON uses a string for the same ID; the two are deliberately different.
func inputJSON(in AdmissionInput) (string, error) {
	type descriptor struct {
		ArtifactID    int64  `json:"artifactId"`
		Role          string `json:"role"`
		SHA256        string `json:"sha256"`
		ContentLength int64  `json:"contentLength"`
		MediaType     string `json:"mediaType"`
		Dialect       string `json:"dialect"`
	}
	describe := func(a ArtifactInput) descriptor {
		return descriptor{a.ID, a.Role, a.SHA256, a.ContentLength, a.MediaType, a.Dialect}
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	err := encoder.Encode(struct {
		Artifacts       []descriptor `json:"artifacts"`
		Venue           string       `json:"venue"`
		ProductFamily   string       `json:"productFamily"`
		PositionMode    string       `json:"positionMode"`
		SettlementAsset string       `json:"settlementAsset"`
		SourceTimezone  string       `json:"sourceTimezone"`
		ReviewTimezone  string       `json:"reviewTimezone"`
	}{
		Artifacts: []descriptor{describe(in.Trade), describe(in.Position)},
		Venue:     in.Venue, ProductFamily: in.ProductFamily, PositionMode: in.PositionMode,
		SettlementAsset: in.SettlementAsset, SourceTimezone: in.SourceTimezone, ReviewTimezone: in.ReviewTimezone,
	})
	return string(bytes.TrimRight(out.Bytes(), "\n")), err
}
