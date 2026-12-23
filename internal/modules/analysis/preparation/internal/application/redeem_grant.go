package application

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/port"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
)

type Redeemer struct {
	withTx port.GrantTx
	files  port.StoredFiles
	tokens GrantTokens
	// slots bounds the downloads whose whole file is in memory.
	slots chan struct{}
}

func NewRedeemer(withTx port.GrantTx, files port.StoredFiles, tokens GrantTokens, maxConcurrent int) (
	*Redeemer, error,
) {
	if withTx == nil || files == nil || tokens == nil || maxConcurrent <= 0 {
		return nil, inputgrant.ErrInvalidArgument
	}

	return &Redeemer{withTx: withTx, files: files, tokens: tokens, slots: make(chan struct{}, maxConcurrent)}, nil
}

// Execute commits the single use before it reads. A later failure never makes the grant usable again.
func (r *Redeemer) Execute(ctx context.Context, token string) (inputgrant.Download, error) {
	var none inputgrant.Download
	hash, ok := r.tokens.VerifiedHash(token)
	if !ok {
		return none, inputgrant.ErrNotFound
	}
	file, err := r.consume(ctx, hash)
	if errors.Is(err, inputgrant.ErrNotFound) || errors.Is(err, inputgrant.ErrNotIssuable) {
		return none, inputgrant.ErrNotFound
	}
	if err != nil {
		return none, grantUnavailable(ctx)
	}

	select {
	case r.slots <- struct{}{}:
	case <-ctx.Done():
		return none, ctx.Err()
	}
	plaintext, err := r.files.Read(ctx, file)
	if err != nil {
		<-r.slots
		return none, grantUnavailable(ctx)
	}

	return inputgrant.Download{
		Body:     &plaintextBody{source: bytes.NewReader(plaintext), plaintext: plaintext, release: r.release},
		ByteSize: file.ByteSize, MediaType: file.MediaType,
	}, nil
}

// consume takes the parent locks before the single-use update, so a deletion that committed first refuses it
// and one that commits later finds the grant used.
func (r *Redeemer) consume(ctx context.Context, hash string) (port.File, error) {
	var file port.File
	err := r.withTx(ctx, func(ctx context.Context, store port.GrantStore, lock record.LockSource) error {
		runID, found, err := store.FindGrantRun(ctx, hash)
		if err != nil {
			return err
		}
		if !found {
			return inputgrant.ErrNotFound
		}
		if _, err := lockGrantRun(ctx, store, lock, runID); err != nil {
			return err
		}
		now, err := store.Now(ctx)
		if err != nil {
			return err
		}

		if file, found, err = store.ConsumeGrant(ctx, hash, liveDeletionGeneration, now); err != nil {
			return err
		}
		if !found {
			return inputgrant.ErrNotFound
		}

		return nil
	})

	return file, err
}

func (r *Redeemer) release() { <-r.slots }

type plaintextBody struct {
	source    *bytes.Reader
	plaintext []byte
	release   func()
}

var _ io.ReadCloser = (*plaintextBody)(nil)

func (b *plaintextBody) Read(p []byte) (int, error) {
	if b.source == nil {
		return 0, fs.ErrClosed
	}

	return b.source.Read(p)
}

// Close is safe to call twice; it is not safe to call while another goroutine reads.
func (b *plaintextBody) Close() error {
	if b.source == nil {
		return nil
	}
	b.source = nil
	clear(b.plaintext)
	b.release()

	return nil
}
