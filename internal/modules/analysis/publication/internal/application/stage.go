package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"slices"
	"strconv"

	result "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/revisionfiles"
)

// chunkBytes is the size of every stored piece of a payload but the last.
const chunkBytes = 1 << 20

// stage stores a verified result in small transactions and seals it. Until then a new claim starts over; from
// then on nothing asks Compute for it again.
func (s *Service) stage(ctx context.Context, r *receipt, spool revisionfiles.Spool, verified result.Verified) error {
	resultID, err := s.dependencies.NewResultID(ctx)
	if err != nil {
		return waiting(waitingLocal)
	}
	d := r.descriptor
	header := port.Stage{
		RunID: r.run.ID, ResultID: resultID, ClaimEpoch: r.claim.Epoch,
		PayloadID: d.PayloadID, ByteSize: d.ByteSize, PayloadSHA256: d.PayloadSHA256,
		ResultHash: verified.ResultHash, EvidenceHash: verified.EvidenceHash,
		CountsJSON: verified.CountsJSON, SectionDigestsJSON: verified.SectionDigestsJSON,
		ResultSchemaVersion: d.ResultSchemaVersion, ResultHashSpecification: d.ResultHashSpecification,
	}

	if err := s.write(ctx, r, func(ctx context.Context, h *held) error {
		if err := h.store.DropStage(ctx, r.run.ID); err != nil {
			return err
		}
		return h.store.AddStage(ctx, header, h.now)
	}); err != nil {
		return err
	}
	for _, metric := range verified.Metrics {
		if err := s.write(ctx, r, func(ctx context.Context, h *held) error {
			return h.store.AddMetric(ctx, r.run.ID, metric)
		}); err != nil {
			return err
		}
	}
	for rows := range slices.Chunk(verified.Memberships, s.settings.RowBatch) {
		if err := s.write(ctx, r, func(ctx context.Context, h *held) error {
			return h.store.AddMemberships(ctx, r.run.ID, rows)
		}); err != nil {
			return err
		}
	}
	for rows := range slices.Chunk(verified.Units, s.settings.RowBatch) {
		if err := s.write(ctx, r, func(ctx context.Context, h *held) error {
			return h.store.AddUnits(ctx, r.run.ID, rows)
		}); err != nil {
			return err
		}
	}
	first := 0
	for rows := range slices.Chunk(verified.Pairs, s.settings.RowBatch) {
		if err := s.write(ctx, r, func(ctx context.Context, h *held) error {
			return h.store.AddPairs(ctx, r.run.ID, first, rows)
		}); err != nil {
			return err
		}
		first += len(rows)
	}
	if err := s.stageChunks(ctx, r, spool); err != nil {
		return err
	}

	return s.seal(ctx, r)
}

// stageChunks copies the payload as it was received. What was read from the disk is hashed once more, because
// these bytes are the result from now on.
func (s *Service) stageChunks(ctx context.Context, r *receipt, spool revisionfiles.Spool) error {
	payload, err := spool.Reader()
	if err != nil {
		return err
	}
	defer payload.Close()

	digest := sha256.New()
	buffer := make([]byte, s.settings.ChunkBatch*chunkBytes)
	for first := 0; ; first += s.settings.ChunkBatch {
		n, err := io.ReadFull(payload, buffer)
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return err
		}
		if n > 0 {
			digest.Write(buffer[:n])
			chunks := slices.Collect(slices.Chunk(buffer[:n], chunkBytes))
			if err := s.write(ctx, r, func(ctx context.Context, h *held) error {
				return h.store.AddChunks(ctx, r.run.ID, first, chunks)
			}); err != nil {
				return err
			}
		}
		if err != nil {
			break
		}
	}
	if hex.EncodeToString(digest.Sum(nil)) != r.descriptor.PayloadSHA256 {
		return waiting(waitingLocal)
	}

	return nil
}

// write runs one staging transaction. It writes nothing once a deletion was admitted, so no row comes back after
// the deletion removed them.
func (s *Service) write(ctx context.Context, r *receipt, change func(context.Context, *held) error) error {
	return s.underClaim(ctx, &r.claim, func(ctx context.Context, h *held) (bool, error) {
		if h.closed || h.broken {
			return false, waiting(waitingLocal)
		}

		return false, change(ctx, h)
	})
}

// seal ends the receipt. The Dispatch stays RESULT_READY for the publication of the stage.
func (s *Service) seal(ctx context.Context, r *receipt) error {
	return s.underClaim(ctx, &r.claim, func(ctx context.Context, h *held) (bool, error) {
		if h.closed || h.broken {
			return false, waiting(waitingLocal)
		}

		d := &h.dispatch
		d.Failures, d.LastFailureCode, d.TransferMismatched = 0, "", false
		d.NextAttemptAt = h.now
		h.release(port.PhaseResultReady)

		return true, h.store.SealStage(ctx, r.run.ID, r.claim.Epoch)
	})
}

func decimal(n int64) string { return strconv.FormatInt(n, 10) }
