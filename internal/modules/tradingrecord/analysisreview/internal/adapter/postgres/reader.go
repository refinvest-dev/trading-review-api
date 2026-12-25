// Package postgres reads the facts of a published Revision that an Analysis result shows.
package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisreview"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/revisionquality"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

var _ contract.Reader = (*Reader)(nil)

type Reader struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func New(pool *pgxpool.Pool, scope *database.Scope) *Reader { return &Reader{pool: pool, scope: scope} }

const owned = ` FROM trading_ledger_revisions r
JOIN trading_books b ON b.id=r.trading_book_id AND b.owner_member_id=$1
WHERE r.id=$2::uuid`

func (r *Reader) Revision(ctx context.Context, ownerID int64, revisionID string) (contract.Revision, error) {
	var capability, quality []byte
	if err := r.scan(ctx, `SELECT r.capability_json,`+revisionquality.Summary+owned, ownerID, revisionID,
		&capability, &quality); err != nil {
		return contract.Revision{}, err
	}
	capabilities, err := decodeCapability(capability)
	if err != nil {
		return contract.Revision{}, err
	}
	if !revisionquality.Valid(quality) {
		return contract.Revision{}, contract.ErrIntegrity
	}

	return contract.Revision{Capability: capabilities, QualitySummary: quality}, nil
}

func (r *Reader) Capability(ctx context.Context, ownerID int64, revisionID string) ([]string, error) {
	var capability []byte
	if err := r.scan(ctx, `SELECT r.capability_json`+owned, ownerID, revisionID, &capability); err != nil {
		return nil, err
	}

	return decodeCapability(capability)
}

// scan leaves database failures as they are, so the transaction owner can classify them.
func (r *Reader) scan(ctx context.Context, query string, ownerID int64, revisionID string, destinations ...any) error {
	err := r.scope.Scan(ctx, r.pool, query, []any{ownerID, revisionID}, destinations...)
	if errors.Is(err, pgx.ErrNoRows) {
		return contract.ErrNotFound
	}

	return err
}

func decodeCapability(raw []byte) ([]string, error) {
	var values []*string
	if json.Unmarshal(raw, &values) != nil || values == nil {
		return nil, contract.ErrIntegrity
	}

	capabilities := make([]string, 0, len(values))
	for _, value := range values {
		if value == nil || *value == "" {
			return nil, contract.ErrIntegrity
		}
		capabilities = append(capabilities, *value)
	}

	return capabilities, nil
}
