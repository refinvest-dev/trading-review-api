package importing

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

func (s *Store) LoadCreationReceiptByID(ctx context.Context, owner account.OwnerID, id importing.ID) (persistence.ImportCreationReceipt, error) {
	if err := s.check(ctx); err != nil {
		return persistence.ImportCreationReceipt{}, err
	}

	var row persistence.ImportCreationReceipt
	var raw string
	var policy importing.Policy
	err := s.scope.Scan(
		ctx,
		s.pool,
		`SELECT id,trading_book_id,owner_member_id,source_timezone,review_timezone,
declared_position_mode,data_policy_version,retention_policy,masking_policy_version,evidence_retention,deletion_policy_version,
version_set_json,status,deletion_generation,deletion_pending,version,created_at,updated_at
FROM trading_import_sessions WHERE id=$1 AND owner_member_id=$2 FOR UPDATE`,
		[]any{int64(id), int64(owner)},
		&row.ID,
		&row.BookID,
		&row.Owner,
		&row.SourceTimezone,
		&row.ReviewTimezone,
		&row.DeclaredPositionMode,
		&policy.DataPolicyVersion,
		&policy.RetentionPolicy,
		&policy.MaskingPolicyVersion,
		&policy.EvidenceRetention,
		&policy.DeletionPolicyVersion,
		&raw,
		&row.Status,
		&row.Generation,
		&row.DeletionPending,
		&row.Version,
		&row.CreatedAt,
		&row.UpdatedAt,
	)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return persistence.ImportCreationReceipt{}, safe(err)
	}

	if err := s.deleted(ctx, owner, int64(id), "TRADING_IMPORT_SESSION"); err != nil {
		return persistence.ImportCreationReceipt{}, err
	}

	if errors.Is(err, pgx.ErrNoRows) {
		return persistence.ImportCreationReceipt{}, command.ErrIntegrity
	}

	if row.DeletionPending {
		return persistence.ImportCreationReceipt{}, command.ErrDeleted
	}

	row.Pins, err = importpins.Decode(policy, raw)
	if err != nil {
		return persistence.ImportCreationReceipt{}, command.ErrIntegrity
	}

	return row, nil
}
