package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/publication"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	result "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/revisionfiles"
)

// receipt is one claimed result on its way to a sealed stage.
type receipt struct {
	claim port.Claim
	run   domain.Run
	// expected is what the descriptor and the payload have to agree with.
	expected   result.Expected
	descriptor result.Descriptor
	// terminal is set once a descriptor is known to be of the Run, also when its result must not be published.
	terminal *result.Terminal
}

// Receive takes one due result from its descriptor to a sealed stage, or stores why it could not.
func (s *Service) Receive(ctx context.Context) (bool, error) {
	claim, found, err := s.claim(ctx, s.settings.Lease, s.dependencies.Queue.Claim)
	if err != nil || !found {
		return false, err
	}

	// The rest of the lease is for storing how the receipt ended.
	work, cancel := context.WithTimeout(ctx, s.settings.Lease-s.settings.Lease/10)
	defer cancel()
	r := receipt{claim: claim}

	return true, s.settle(ctx, &r, s.receive(work, &r))
}

func (s *Service) receive(ctx context.Context, r *receipt) error {
	if err := s.confirm(ctx, r); err != nil {
		return err
	}
	if err := s.describe(ctx, r); err != nil {
		return err
	}

	spool, err := s.dependencies.Spools(ctx, r.run.RevisionID)
	if err != nil {
		// A deletion that has started is found under the locks.
		return waiting(waitingLocal)
	}
	defer spool.Close()

	if err := s.download(ctx, r, spool); err != nil {
		return err
	}
	verified, err := s.verify(ctx, r, spool)
	if err != nil {
		return err
	}

	return s.stage(ctx, r, spool, verified)
}

// confirm checks under the locks that the claimed result is still worth asking for, and reads what it has to
// agree with.
func (s *Service) confirm(ctx context.Context, r *receipt) error {
	return s.underClaim(ctx, &r.claim, func(ctx context.Context, h *held) (bool, error) {
		if h.closed || h.broken {
			// settle finds the same and stores it.
			return false, waiting(waitingLocal)
		}
		if h.expired() {
			return false, failed(result.CodePayloadExpired)
		}

		inputHash, bound, err := h.store.LoadInputHash(ctx, h.run.ID)
		if err != nil {
			return false, err
		}
		versions, err := domain.ParseVersionSet(h.run.VersionSet)
		d := h.dispatch
		if err != nil || !bound || d.JobID == "" || d.AttemptToken == "" || d.PayloadID == "" || d.ResultHash == "" {
			return false, heldBy(heldBroken)
		}
		r.run = h.run
		r.expected = result.Expected{
			RunID: h.run.ID, JobID: d.JobID, InputHash: inputHash, ConfigHash: h.run.ConfigHash, VersionSet: versions,
			AttemptToken: d.AttemptToken, PayloadID: d.PayloadID, ResultHash: d.ResultHash,
			MaxPayloadBytes: d.MaxPayloadBytes,
		}

		return false, nil
	})
}

// describe reads the descriptor, judges it and stores when the payload expires (D14-3). From then on a restart
// knows when to stop asking.
func (s *Service) describe(ctx context.Context, r *receipt) error {
	lookup := s.dependencies.Compute.Descriptor(ctx, r.expected.JobID)
	switch lookup.Outcome {
	case port.Received:
	case port.Expired:
		return failed(result.CodePayloadExpired)
	case port.Malformed:
		return failed(result.CodeSchema)
	case port.Refused:
		return stop{why: waitingRefused, reason: contract.ErrAccessRefused}
	case port.Unknown:
		return s.missing(ctx, r)
	default:
		return waiting(waitingUnavailable)
	}

	judgement := r.expected.Judge(lookup.Descriptor)
	if judgement.Code != "" {
		return failed(judgement.Code)
	}
	terminal := lookup.Descriptor.Terminal(r.run.ID)
	r.terminal = &terminal
	if judgement.Stale {
		return heldBy(heldStale)
	}
	r.descriptor = lookup.Descriptor

	return s.underClaim(ctx, &r.claim, func(_ context.Context, h *held) (bool, error) {
		if h.closed || h.broken {
			return false, waiting(waitingLocal)
		}
		h.dispatch.ExpiresAt = terminal.ExpiresAt
		if h.expired() {
			return false, failed(result.CodePayloadExpired)
		}

		return true, nil
	})
}

// missing is a completed job that Compute does not have. While the payload is known not to have expired it may
// come back; without that knowledge nothing would ever end the waiting.
func (s *Service) missing(ctx context.Context, r *receipt) error {
	known := false
	if err := s.underClaim(ctx, &r.claim, func(_ context.Context, h *held) (bool, error) {
		known = !h.dispatch.ExpiresAt.IsZero()
		return false, nil
	}); err != nil {
		return err
	}
	if !known {
		return heldBy(heldUnknown)
	}

	return waiting(waitingUnavailable)
}

func (s *Service) download(ctx context.Context, r *receipt, sink io.Writer) error {
	d := r.descriptor
	transfer := s.dependencies.Compute.Payload(ctx, port.Download{
		PayloadID: d.PayloadID, Size: d.ByteSize, SHA256: d.PayloadSHA256, Maximum: r.expected.MaxPayloadBytes,
	}, sink)
	switch transfer.Outcome {
	case port.Received:
		return nil
	case port.Expired:
		return failed(result.CodePayloadExpired)
	case port.Rejected:
		return failed(transfer.Code)
	case port.Mismatched:
		return stop{code: transfer.Code, mismatch: true}
	case port.Refused:
		return stop{why: waitingRefused, reason: contract.ErrAccessRefused}
	default:
		return waiting(waitingUnavailable)
	}
}

// verify reads the spool under the contract's rules. The bytes are hashed again: a fault of the local disk must
// not be taken for one of the payload.
func (s *Service) verify(ctx context.Context, r *receipt, spool revisionfiles.Spool) (result.Verified, error) {
	references, err := s.references(ctx, r.run)
	if err != nil {
		return result.Verified{}, err
	}

	payload, err := spool.Reader()
	if err != nil {
		return result.Verified{}, err
	}
	defer payload.Close()
	digest := sha256.New()
	read := io.TeeReader(payload, digest)

	verified, verifyErr := result.Verify(ctx, read, r.expected, r.descriptor, references)
	if _, err := io.Copy(io.Discard, read); err != nil {
		return result.Verified{}, err
	}
	if hex.EncodeToString(digest.Sum(nil)) != r.descriptor.PayloadSHA256 {
		return result.Verified{}, waiting(waitingLocal)
	}
	if code := result.RejectionCode(verifyErr); code != "" {
		return result.Verified{}, failed(code)
	}

	return verified, verifyErr
}
