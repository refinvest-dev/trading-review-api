package importing

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

func (s *Store) LoadCreationReceiptByID(ctx context.Context, owner account.OwnerID, id importing.ID) (persistence.ImportCreationReceipt, error) {
	if err := s.check(ctx); err != nil {
		return persistence.ImportCreationReceipt{}, err
	}

	var row persistence.ImportCreationReceipt
	var raw *string
	var native *int64
	var policy importing.Policy
	err := s.scope.Scan(
		ctx,
		s.pool,
		`SELECT id,trading_book_id,owner_member_id,source_timezone,review_timezone,
declared_position_mode,data_policy_version,retention_policy,masking_policy_version,evidence_retention,deletion_policy_version,
CASE WHEN octet_length(version_set_json)<=$3 THEN version_set_json END,status,deletion_generation,deletion_pending,version,created_at,updated_at,native_pin_origin_id
FROM trading_import_sessions WHERE id=$1 AND owner_member_id=$2 FOR UPDATE`,
		[]any{int64(id), int64(owner), pinport.MaxPinBytes},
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
		&native,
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

	if raw == nil || native == nil || *native != int64(id) {
		// NULL compatibility is not proof of a supported historical producer.
		return persistence.ImportCreationReceipt{}, command.ErrIntegrity
	}
	var manifest, evidence []byte
	var manifestSize, evidenceSize int64
	err = s.scope.Scan(ctx, s.pool, `
SELECT o.hash_rule_id,o.manifest_sha256,o.profile_id,o.approval_evidence_sha256,o.terms_snapshot_id,o.terms_sha256,
 CASE WHEN octet_length(m.content_bytes)<=$3 THEN m.content_bytes END,m.byte_count,
 CASE WHEN octet_length(e.content_bytes)<=$4 THEN e.content_bytes END,e.byte_count
FROM trading_import_pin_origins o
JOIN trading_import_pin_artifacts m ON m.content_sha256=o.manifest_sha256
JOIN trading_import_pin_artifacts e ON e.content_sha256=o.approval_evidence_sha256
WHERE o.session_id=$1 AND o.owner_member_id=$2`,
		[]any{int64(id), int64(owner), pinport.MaxManifestBytes, pinport.MaxEvidenceBytes},
		&row.Origin.HashRule, &row.Origin.ManifestSHA256, &row.Origin.ProfileID,
		&row.Origin.EvidenceSHA256, &row.Origin.TermsID, &row.Origin.TermsSHA256,
		&manifest, &manifestSize, &evidence, &evidenceSize)
	if errors.Is(err, pgx.ErrNoRows) {
		return persistence.ImportCreationReceipt{}, command.ErrIntegrity
	}
	if err != nil {
		return persistence.ImportCreationReceipt{}, safe(err)
	}
	if len(manifest) == 0 || len(evidence) == 0 || manifestSize != int64(len(manifest)) || evidenceSize != int64(len(evidence)) {
		return persistence.ImportCreationReceipt{}, command.ErrIntegrity
	}
	row.Pins, err = importpins.DecodeNativeReceipt(policy, *raw, row.Origin, string(manifest), string(evidence))
	if err != nil {
		return persistence.ImportCreationReceipt{}, pinReadError(err)
	}
	return row, nil
}
