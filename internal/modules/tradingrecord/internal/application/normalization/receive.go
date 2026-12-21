package normalization

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strconv"
	"time"

	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/compute"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
)

var (
	ErrReceiveInput       = errors.New("invalid Normalization result settings")
	ErrReceiveUnavailable = errors.New("normalization result receipt is unavailable")
	// errLeaseLost ends the work of a claim that another one owns now.
	errLeaseLost = errors.New("result lease lost")
	// errOutOfTime stops the work of a claim while its outcome can still be recorded.
	errOutOfTime = errors.New("result work ran out of time")
)

const (
	batchRows  = 100
	batchBytes = 4 << 20
	// One part in recordShare of a lease is kept for recording work that did not finish.
	recordShare = 10
)

// RunResultRecording runs fn in one transaction and reports success only after commit.
type RunResultRecording func(context.Context, func(context.Context, persistence.ResultStore) error) error

type ReceiverDependencies struct {
	Queue   persistence.ResultQueue
	Stages  persistence.StageReader
	Record  RunResultRecording
	Compute compute.NormalizationResults
	Spools  storage.ResultSpools
	Lease   time.Duration
	Now     func() time.Time
	// NewID returns a new UUID for claims.
	NewID func() (string, error)
	// Jitter returns a factor in [0,1).
	Jitter func() float64
}

type Receiver struct{ deps ReceiverDependencies }

func NewReceiver(deps ReceiverDependencies) (*Receiver, error) {
	if deps.Queue == nil || deps.Stages == nil || deps.Record == nil || deps.Compute == nil || deps.Spools == nil ||
		deps.Lease <= 0 || deps.Now == nil || deps.NewID == nil || deps.Jitter == nil {
		return nil, ErrReceiveInput
	}
	return &Receiver{deps: deps}, nil
}

// Execute receives, verifies and publishes at most one completed result and reports whether it claimed one.
// Work that outlives its share of the lease is recorded as a failed attempt and reports context.DeadlineExceeded.
func (r *Receiver) Execute(ctx context.Context) (bool, error) {
	handled, err := r.receiveOne(ctx)
	if errors.Is(err, errLeaseLost) {
		err = nil
	}
	if errors.Is(err, errOutOfTime) {
		return handled, context.DeadlineExceeded
	}
	if err != nil {
		if cause := ctx.Err(); cause != nil {
			return handled, cause
		}
		return handled, ErrReceiveUnavailable
	}
	return handled, nil
}

// receipt is one claim with the verified input of its Run.
type receipt struct {
	// header is the descriptor this receipt is bound to, once one is known.
	header    *persistence.StageHeader
	claim     persistence.ClaimedResult
	artifacts []domain.ArtifactInput
	versions  domain.VersionSet
	// mismatch is the transfer fault this payload already had; it allows no further re-read.
	mismatch string
}

func (r *Receiver) receiveOne(ctx context.Context) (bool, error) {
	nonce, err := r.deps.NewID()
	if err != nil {
		return false, err
	}
	// The work ends before the claim does.
	work, cancel := context.WithTimeoutCause(ctx, r.deps.Lease-r.deps.Lease/recordShare, errOutOfTime)
	defer cancel()

	now := r.deps.Now()
	claim, found, err := r.deps.Queue.ClaimResultReady(ctx, nonce, now, now.Add(r.deps.Lease))
	if err != nil || !found {
		return false, err
	}

	run := &receipt{claim: claim}
	if transferFault(claim.LastFailureCode) {
		run.mismatch = claim.LastFailureCode
	}
	err = r.settle(work, run)
	// A canceled caller, such as a draining Worker, is no failure of the result and records nothing.
	if err == nil || errors.Is(err, errLeaseLost) || ctx.Err() != nil || context.Cause(work) != errOutOfTime {
		return true, err
	}
	// Recording the attempt spends the Run's budget and makes the dispatch due behind the waiting ones.
	if err := r.retry(ctx, *run, domain.TemporaryFailure); err != nil {
		return true, err
	}
	return true, errOutOfTime
}

// settle settles one claim. It leaves in run what a later record of the same claim needs.
func (r *Receiver) settle(ctx context.Context, run *receipt) error {
	stored, ok := verify(persistence.ClaimedPoll{ClaimedDispatch: run.claim.ClaimedDispatch})
	if !ok {
		return r.finish(ctx, *run, domain.InternalError)
	}
	run.artifacts, run.versions = stored.artifacts, stored.versions
	if run.claim.DispatchPin != run.claim.RunPin {
		return r.finish(ctx, *run, domain.PinMismatch)
	}
	staged, found, err := r.deps.Stages.Load(ctx, run.claim.RunID)
	if err != nil {
		return err
	}
	if found {
		run.header = &staged.Header
	}
	// Nothing is downloaded for a Run whose Session or Book moved on.
	current, err := r.record(ctx, *run, func(context.Context, persistence.ResultStore, time.Time) error { return nil })
	if err != nil || !current {
		return err
	}
	return r.receive(ctx, run, staged, found)
}

// receive reuses a complete stage or downloads and stages the payload, then verifies and publishes it.
func (r *Receiver) receive(ctx context.Context, run *receipt, stored persistence.Stored, found bool) error {
	complete := found && stored.Base != ""

	header := stored.Header
	var identity compute.ResultDescriptor
	if complete {
		identity = r.storedDescriptor(*run, header)
	} else {
		lookup := r.deps.Compute.Result(ctx, run.claim.JobID)
		if err := ctx.Err(); err != nil {
			return err
		}
		switch lookup.Outcome {
		case compute.ResultRetry:
			return r.retry(ctx, *run, lookup.Code)
		case compute.ResultRefused:
			return r.finish(ctx, *run, lookup.Code)
		}
		identity = lookup.Descriptor
		header = stageHeader(identity)
	}
	if code := r.checkDescriptor(*run, identity, complete); code != "" {
		return r.finish(ctx, *run, code)
	}
	run.header = &header

	if !complete {
		code, err := r.download(ctx, run, header)
		if err != nil {
			return err
		}
		switch code {
		case "":
		case domain.TemporaryFailure, domain.PayloadStreamAborted:
			return r.retry(ctx, *run, code)
		case errObsoleteCode:
			return nil
		default:
			return r.finish(ctx, *run, code)
		}
	}

	verified, err := r.verifyStage(ctx, *run, header)
	if err == nil {
		err = r.publish(ctx, *run, header, verified)
	}
	code, safe := domain.ResultCode(err)
	switch {
	case safe:
		return r.finish(ctx, *run, code)
	case err == nil || errors.Is(err, errLeaseLost) || ctx.Err() != nil:
		return err
	}
	// A commit whose outcome is unknown ends here too: a published dispatch no longer accepts the retry.
	return r.retry(ctx, *run, domain.TemporaryFailure)
}

// storedDescriptor rebuilds the descriptor of a complete stage, which outlives the payload at Compute.
func (r *Receiver) storedDescriptor(run receipt, h persistence.StageHeader) compute.ResultDescriptor {
	var identity struct {
		Specification string          `json:"hashSpecificationVersion"`
		Target        json.RawMessage `json:"targetVersionSet"`
	}
	// The stored identity was verified when the claim was read.
	_ = json.Unmarshal([]byte(run.claim.IdentityJSON), &identity)
	return compute.ResultDescriptor{
		JobID: h.JobID, LogicalJobID: run.claim.DispatchID, RunID: run.claim.RunID, PayloadID: h.PayloadID,
		ByteSize: h.ByteSize, PayloadSHA256: h.TransportSHA256, AttemptToken: h.AttemptToken,
		DeletionGeneration: h.DeletionGeneration, InputSetHash: run.claim.InputFingerprint,
		HashSpecification: identity.Specification, TargetVersionSet: identity.Target,
		ResultSchemaVersion: h.ResultSchemaVersion, ResultHashSpecification: h.ResultHashSpecification,
		DeliveryPolicyVersion: h.DeliveryPolicyVersion, ContentEncoding: h.ContentEncoding, ExpiresAt: h.ExpiresAt,
	}
}

func stageHeader(d compute.ResultDescriptor) persistence.StageHeader {
	return persistence.StageHeader{
		PayloadID: d.PayloadID, JobID: d.JobID, AttemptToken: d.AttemptToken, DeletionGeneration: d.DeletionGeneration,
		ByteSize: d.ByteSize, TransportSHA256: d.PayloadSHA256, ResultHash: d.ResultHash,
		ManifestHash: d.ReconciliationManifestHash, ExpiresAt: d.ExpiresAt,
		DeliveryPolicyVersion: d.DeliveryPolicyVersion, ContentEncoding: d.ContentEncoding,
		ResultSchemaVersion: d.ResultSchemaVersion, ResultHashSpecification: d.ResultHashSpecification,
		Counts: d.Counts, SectionDigests: d.SectionDigests,
	}
}

// checkDescriptor compares the descriptor with the Run before a byte is downloaded.
func (r *Receiver) checkDescriptor(run receipt, d compute.ResultDescriptor, complete bool) string {
	var policy struct {
		Version   string   `json:"policyVersion"`
		Encodings []string `json:"acceptedContentEncodings"`
		Maximum   int64    `json:"maxAcceptedPayloadBytes"`
	}
	claim := run.claim
	if json.Unmarshal([]byte(claim.DeliveryPolicyJSON), &policy) != nil {
		return domain.SchemaUnsupported
	}
	switch {
	case d.ResultSchemaVersion != claim.RunPin.SchemaVersion ||
		d.ResultHashSpecification != claim.RunPin.HashSpecificationVersion:
		return domain.PinMismatch
	case d.JobID != claim.JobID || d.LogicalJobID != claim.DispatchID || d.RunID != claim.RunID ||
		d.AttemptToken != claim.AttemptToken || d.DeletionGeneration != claim.Generation ||
		d.InputSetHash != claim.InputFingerprint ||
		!run.versions.Matches(d.HashSpecification, d.TargetVersionSet):
		return domain.InputHashMismatch
	case d.DeliveryPolicyVersion != policy.Version:
		return domain.SchemaUnsupported
	case !slices.Contains(policy.Encodings, d.ContentEncoding):
		return domain.EncodingUnsupported
	case d.ByteSize > policy.Maximum:
		return domain.PayloadLimitExceeded
	case d.ByteSize < 1 || len(d.PayloadSHA256) != 64 || d.PayloadID == "":
		return domain.SchemaUnsupported
	case !complete && !d.ExpiresAt.After(r.deps.Now()):
		return domain.ResultNotAvailable
	}
	return ""
}

// errObsoleteCode marks a receipt already settled because its scope closed.
const errObsoleteCode = "OBSOLETE"

func transferFault(code string) bool {
	return code == domain.TransportHashMismatch || code == domain.PayloadLengthMismatch
}

// download stages one authenticated copy. A transfer fault allows one more full read of the same payload, also
// across claims.
func (r *Receiver) download(ctx context.Context, run *receipt, header persistence.StageHeader) (string, error) {
	var policy struct {
		Maximum int64 `json:"maxAcceptedPayloadBytes"`
	}
	if err := json.Unmarshal([]byte(run.claim.DeliveryPolicyJSON), &policy); err != nil {
		return domain.SchemaUnsupported, nil
	}
	for {
		code, err := r.transfer(ctx, *run, header, policy.Maximum)
		if err != nil || !transferFault(code) || run.mismatch != "" {
			return code, err
		}
		run.mismatch = code
		kept, err := r.record(ctx, *run, func(ctx context.Context, store persistence.ResultStore, now time.Time) error {
			held, err := store.RememberFailure(ctx, run.claim.ClaimedDispatch, code, now)
			if err == nil && !held {
				return errLeaseLost
			}
			return err
		})
		if err != nil || !kept {
			return errObsoleteCode, err
		}
	}
}

// transfer copies the payload into a spool and stages it only after the whole transport hash matched.
func (r *Receiver) transfer(ctx context.Context, run receipt, header persistence.StageHeader, maximum int64) (
	code string, err error,
) {
	spool, err := r.deps.Spools.Create(ctx, run.claim.RunID)
	if err != nil {
		return domain.PayloadStreamAborted, nil
	}
	// A copy that cannot be removed now is removed with the Run's workspace.
	defer func() { _ = spool.Close() }()

	got := r.deps.Compute.Download(ctx,
		compute.ResultDownload{PayloadID: header.PayloadID, Size: header.ByteSize, Maximum: maximum}, spool)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if got.Code != "" {
		return got.Code, nil
	}
	if got.SHA256 != header.TransportSHA256 {
		return domain.TransportHashMismatch, nil
	}

	input, err := spool.Reader()
	if err != nil {
		return domain.TemporaryFailure, nil
	}
	defer func() { _ = input.Close() }()
	return r.stage(ctx, run, header, input)
}

// stage parses the spooled bytes into bounded batches. Every batch is written under the held lease.
func (r *Receiver) stage(ctx context.Context, run receipt, header persistence.StageHeader, input io.Reader) (string, error) {
	limits, err := declaredLimits(header)
	if err != nil {
		return domain.SchemaUnsupported, nil
	}
	current, err := r.record(ctx, run, func(ctx context.Context, store persistence.ResultStore, now time.Time) error {
		held, err := store.HoldLease(ctx, run.claim.ClaimedDispatch, now)
		if err != nil {
			return err
		}
		if !held {
			return errLeaseLost
		}
		return store.BeginStage(ctx, run.claim.RunID, header, now)
	})
	if code, safe := domain.ResultCode(err); safe {
		return code, nil
	}
	if err != nil || !current {
		return errObsoleteCode, err
	}

	var batch []domain.StagedItem
	size := 0
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := r.fenced(ctx, run, func(ctx context.Context, store persistence.ResultStore) error {
			return store.StageItems(ctx, run.claim.RunID, batch)
		})
		batch, size = batch[:0], 0
		return err
	}
	received := map[string]int64{}
	digest := sha256.New()

	base, err := r.deps.Compute.Read(io.TeeReader(input, digest), run.claim.RunPin, func(section string, value any) error {
		limit, declared := limits[section]
		if !declared {
			return domain.ResultError{Code: domain.SchemaUnsupported}
		}
		if received[section]++; received[section] > limit {
			// A supplement row beyond the declared review units has no unit to belong to.
			if section == domain.AnalyticsInputSupplementRows {
				return domain.ResultError{Code: domain.EvidenceInvalid}
			}
			return domain.ResultError{Code: domain.CountMismatch}
		}
		item, err := domain.NewStagedItem(section, value)
		if err != nil {
			return err
		}
		batch, size = append(batch, item), size+len(item.JSON)
		if len(batch) >= batchRows || size >= batchBytes {
			return flush()
		}
		return nil
	})
	if err == nil {
		err = flush()
	}
	if err == nil && hex.EncodeToString(digest.Sum(nil)) != header.TransportSHA256 {
		// The local copy changed after it was authenticated.
		return domain.TemporaryFailure, nil
	}
	if err == nil {
		// The descriptor already carries the Run's pair.
		_, err = domain.CheckDocumentPin(base, run.claim.RunPin)
	}
	if err == nil {
		var raw []byte
		if raw, err = json.Marshal(base); err == nil {
			err = r.fenced(ctx, run, func(ctx context.Context, store persistence.ResultStore) error {
				return store.SaveStageBase(ctx, run.claim.RunID, string(raw))
			})
		}
	}
	return stageOutcome(ctx, err)
}

func stageOutcome(ctx context.Context, err error) (string, error) {
	switch code, safe := domain.ResultCode(err); {
	case err == nil:
		return "", nil
	case safe:
		return code, nil
	case errors.Is(err, errLeaseLost) || ctx.Err() != nil:
		return "", err
	}
	return domain.TemporaryFailure, nil
}

// fenced runs one stage write in a transaction that first locks the claimed dispatch.
func (r *Receiver) fenced(ctx context.Context, run receipt, write func(context.Context, persistence.ResultStore) error) error {
	return r.deps.Record(ctx, func(ctx context.Context, store persistence.ResultStore) error {
		held, err := store.HoldLease(ctx, run.claim.ClaimedDispatch, r.deps.Now())
		if err != nil {
			return err
		}
		if !held {
			return errLeaseLost
		}
		return write(ctx, store)
	})
}

// declaredLimits caps every section at the count the descriptor declares.
func declaredLimits(header persistence.StageHeader) (map[string]int64, error) {
	var digests []struct {
		Section string `json:"sectionType"`
		Count   int64  `json:"itemCount"`
	}
	var counts map[string]int64
	if json.Unmarshal(header.SectionDigests, &digests) != nil || json.Unmarshal(header.Counts, &counts) != nil {
		return nil, ErrReceiveInput
	}
	limits := map[string]int64{}
	for _, digest := range digests {
		if _, repeated := limits[digest.Section]; repeated || digest.Count < 0 {
			return nil, ErrReceiveInput
		}
		limits[digest.Section] = digest.Count
	}
	limits[domain.ValidationIssues] = counts["validationIssueCount"]
	if header.ResultSchemaVersion == domain.ResultPinV2.SchemaVersion {
		// The rows are nested inside one section digest, so their cap is the declared review units.
		limits[domain.AnalyticsInputSupplementRows] = counts["reviewUnitCount"]
	}
	return limits, nil
}

// verifyStage recomputes the result from the stored rows, independently of what was parsed.
func (r *Receiver) verifyStage(ctx context.Context, run receipt, header persistence.StageHeader) (
	domain.VerifiedResult, error,
) {
	none := domain.VerifiedResult{}
	stored, found, err := r.deps.Stages.Load(ctx, run.claim.RunID)
	if err != nil {
		return none, err
	}
	if !found || stored.Base == "" {
		return none, errLeaseLost
	}
	decoded, err := domain.DecodeStored(stored.Base)
	if err != nil {
		return none, err
	}
	base, ok := decoded.(map[string]any)
	if !ok {
		return none, domain.ResultError{Code: domain.SchemaUnsupported}
	}
	verified, err := domain.VerifyStaged(base, r.deps.Stages.Stage(ctx, run.claim.RunID), domain.ResultExpectation{
		RunID: run.claim.RunID, JobID: run.claim.JobID, LogicalJobID: run.claim.DispatchID,
		SessionID: strconv.FormatInt(run.claim.SessionID, 10), AttemptToken: run.claim.AttemptToken,
		Generation: run.claim.Generation, InputFingerprint: run.claim.InputFingerprint, Versions: run.versions,
		Pin: run.claim.RunPin, Artifacts: run.artifacts,
	})
	if err != nil {
		return none, err
	}
	invalid, err := r.deps.Stages.InvalidEvidence(ctx, run.claim.RunID, run.artifacts)
	if err != nil {
		return none, err
	}
	if invalid {
		return none, domain.ResultError{Code: domain.EvidenceInvalid}
	}
	return verified, matchHeader(verified, header)
}

// matchHeader compares the recomputed values with what the descriptor announced.
func matchHeader(verified domain.VerifiedResult, header persistence.StageHeader) error {
	switch {
	case verified.ManifestHash != header.ManifestHash:
		return domain.ResultError{Code: domain.ManifestHashMismatch}
	case verified.ResultHash != header.ResultHash:
		return domain.ResultError{Code: domain.ResultHashMismatch}
	case !sameJSON(verified.Counts, header.Counts):
		return domain.ResultError{Code: domain.CountMismatch}
	case !sameJSON(verified.SectionDigests, header.SectionDigests):
		return domain.ResultError{Code: domain.SectionHashMismatch}
	}
	return nil
}

func sameJSON(verified any, declared json.RawMessage) bool {
	value, err := domain.DecodeStored(string(declared))
	if err != nil {
		return false
	}
	left, errLeft := domain.Canonical(verified)
	right, errRight := domain.Canonical(value)
	return errLeft == nil && errRight == nil && string(left) == string(right)
}

// finish ends the Run as failed and drops its stage.
func (r *Receiver) finish(ctx context.Context, run receipt, code string) error {
	_, err := r.record(ctx, run, func(ctx context.Context, store persistence.ResultStore, now time.Time) error {
		return failReceipt(ctx, store, run.claim.ClaimedDispatch, code, now)
	})
	return err
}

func failReceipt(ctx context.Context, store persistence.ResultStore, claim persistence.ClaimedDispatch, code string,
	now time.Time,
) error {
	changed, err := store.MarkFailed(ctx, claim,
		persistence.DispatchFailure{Code: code, UserAction: "WAIT_FOR_RECOVERY"}, now)
	if err != nil || !changed {
		return err
	}
	return store.DiscardStage(ctx, claim.RunID)
}

// nextAttempt applies the policy pinned on the Run; an unreadable policy has no budget.
func (r *Receiver) nextAttempt(run receipt, now time.Time) (time.Time, bool) {
	policy, err := domain.ParseRetryPolicy(run.claim.RetryPolicyJSON)
	if err != nil {
		return time.Time{}, false
	}
	return policy.NextAttempt(run.claim.AttemptCount, run.claim.RunCreatedAt, now, 0, r.deps.Jitter())
}

// retry waits for the next claim while the Run's budget lasts.
func (r *Receiver) retry(ctx context.Context, run receipt, code string) error {
	_, err := r.record(ctx, run, func(ctx context.Context, store persistence.ResultStore, now time.Time) error {
		next, ok := r.nextAttempt(run, now)
		if !ok {
			return failReceipt(ctx, store, run.claim.ClaimedDispatch, code, now)
		}
		// The spent re-read stays recorded across later claims.
		kept := code
		if run.mismatch != "" {
			kept = run.mismatch
		}
		_, err := store.RetryResult(ctx, run.claim.ClaimedDispatch, kept, next, now)
		return err
	})
	return err
}
