// Package importing implements Tx-bound creation using existing Trading Review relations.
package importing

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type Store struct {
	pool        *pgxpool.Pool
	scope       *database.Scope
	fencedOwner account.OwnerID
	fencedKey   string
	newFence    bool
	inserted    importing.ID
	creation    *persistence.ImportCreationReceipt
}

const operation = "createTradingImportSession"

const pendingFingerprint = "0000000000000000000000000000000000000000000000000000000000000000"

var _ persistence.ImportCreationStore = (*Store)(nil)

func New(pool *pgxpool.Pool, scope *database.Scope) *Store {
	return &Store{pool: pool, scope: scope}
}

func (s *Store) Lookup(ctx context.Context, owner account.OwnerID, key string) (persistence.ImportCreationClaim, error) {
	if err := s.check(ctx); err != nil {
		return persistence.ImportCreationClaim{}, err
	}

	var id *int64
	var fp string
	err := s.scope.Scan(
		ctx,
		s.pool,
		`SELECT resource_id,payload_fingerprint FROM trading_idempotency
WHERE owner_member_id=$1 AND operation_id=$2 AND request_key=$3 FOR UPDATE`,
		[]any{int64(owner), operation, key},
		&id,
		&fp,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return persistence.ImportCreationClaim{New: true}, nil
	}

	if err != nil {
		return persistence.ImportCreationClaim{}, safe(err)
	}

	claim := persistence.ImportCreationClaim{Fingerprint: fp}
	if id != nil {
		claim.SessionID = importing.ID(*id)
	}

	return claim, nil
}

func (s *Store) AcquireFence(ctx context.Context, owner account.OwnerID, key string) (persistence.ImportCreationClaim, error) {
	if err := s.check(ctx); err != nil {
		return persistence.ImportCreationClaim{}, err
	}

	if s.fencedKey != "" || owner <= 0 || key == "" {
		return persistence.ImportCreationClaim{}, command.ErrIntegrity
	}

	n, err := s.scope.Exec(
		ctx,
		s.pool,
		`INSERT INTO trading_idempotency(owner_member_id,operation_id,request_key,payload_fingerprint)
VALUES($1,$2,$3,$4) ON CONFLICT(owner_member_id,operation_id,request_key) DO NOTHING`,
		int64(owner),
		operation,
		key,
		pendingFingerprint,
	)
	if err != nil {
		return persistence.ImportCreationClaim{}, safe(err)
	}

	s.fencedOwner, s.fencedKey, s.newFence = owner, key, n == 1
	if n == 1 {
		return persistence.ImportCreationClaim{New: true}, nil
	}

	return s.Lookup(ctx, owner, key)
}

func (s *Store) Insert(ctx context.Context, session *importing.Session, prepared pinport.PreparedSelection) (persistence.ImportCreationReceipt, error) {
	if err := s.check(ctx); err != nil {
		return persistence.ImportCreationReceipt{}, err
	}

	row, err := session.Snapshot()
	if err != nil || !s.newFence || s.inserted != 0 || row.Owner != s.fencedOwner {
		return persistence.ImportCreationReceipt{}, command.ErrIntegrity
	}

	pins := prepared.Pins()
	if pins.Policy() != row.Policy || !reflect.DeepEqual(pins.Versions(), row.Versions) {
		return persistence.ImportCreationReceipt{}, command.ErrIntegrity
	}
	if _, err := importpins.BindNative(pins, prepared.Origin(), prepared.Archives()); err != nil {
		return persistence.ImportCreationReceipt{}, pinReadError(err)
	}
	raw := pins.VersionsJSON()

	for _, id := range []string{
		row.Policy.DataPolicyVersion,
		row.Policy.RetentionPolicy,
		row.Policy.MaskingPolicyVersion,
		row.Policy.DeletionPolicyVersion,
	} {
		if utf8.RuneCountInString(id) > 100 {
			return persistence.ImportCreationReceipt{}, command.ErrIntegrity
		}
	}

	if _, err := s.LoadParentByBookID(ctx, row.Owner, row.BookID); err != nil {
		return persistence.ImportCreationReceipt{}, err
	}

	if err := s.adoptArchives(ctx, prepared.Archives()); err != nil {
		return persistence.ImportCreationReceipt{}, err
	}

	n, err := s.scope.Exec(ctx, s.pool, `INSERT INTO trading_import_sessions
(id,trading_book_id,owner_member_id,source_timezone,review_timezone,declared_position_mode,data_policy_version,
retention_policy,masking_policy_version,evidence_retention,deletion_policy_version,version_set_json,status,
deletion_generation,deletion_pending,created_at,updated_at,version,native_pin_origin_id)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'RECEIVED',0,false,$13,$13,0,$1)`,
		int64(row.ID), int64(row.BookID), int64(row.Owner), row.SourceTimezone, row.ReviewTimezone,
		row.DeclaredPositionMode, row.Policy.DataPolicyVersion, row.Policy.RetentionPolicy, row.Policy.MaskingPolicyVersion,
		row.Policy.EvidenceRetention, row.Policy.DeletionPolicyVersion, raw, row.CreatedAt)
	if err != nil {
		return persistence.ImportCreationReceipt{}, safe(err)
	}

	if n != 1 {
		return persistence.ImportCreationReceipt{}, command.ErrIntegrity
	}

	if err := s.insertOrigin(ctx, row.Owner, row.ID, prepared.Origin()); err != nil {
		return persistence.ImportCreationReceipt{}, err
	}
	receipt, err := s.LoadCreationReceiptByID(ctx, row.Owner, row.ID)
	if err != nil {
		return persistence.ImportCreationReceipt{}, err
	}
	s.inserted, s.creation = row.ID, &receipt
	return receipt, nil
}

func (s *Store) Complete(
	ctx context.Context,
	owner account.OwnerID,
	key string,
	id importing.ID,
	fp string,
) error {
	if err := s.check(ctx); err != nil {
		return err
	}

	if !s.newFence ||
		owner != s.fencedOwner ||
		key != s.fencedKey ||
		id != s.inserted || s.creation == nil ||
		id <= 0 ||
		len(fp) != 64 ||
		strings.Trim(fp, "0123456789abcdef") != "" {
		return command.ErrIntegrity
	}

	if _, err := s.LoadParentByBookID(ctx, owner, s.creation.BookID); err != nil {
		return err
	}

	current, err := s.LoadCreationReceiptByID(ctx, owner, id)
	if err != nil {
		return err
	}
	if !sameCreationBinding(*s.creation, current) {
		return command.ErrIntegrity
	}

	n, err := s.scope.Exec(ctx, s.pool, `UPDATE trading_idempotency SET resource_id=$4,payload_fingerprint=$5
WHERE owner_member_id=$1 AND operation_id=$2 AND request_key=$3 AND resource_id IS NULL AND payload_fingerprint=$6
AND EXISTS(
 SELECT 1 FROM trading_import_sessions s
 JOIN trading_import_pin_origins o ON (o.session_id,o.owner_member_id)=(s.id,s.owner_member_id)
 WHERE s.id=$4 AND s.owner_member_id=$1 AND s.native_pin_origin_id=s.id
 AND o.hash_rule_id=$7 AND o.manifest_sha256=$8 AND o.profile_id=$9
 AND o.approval_evidence_sha256=$10 AND o.terms_snapshot_id=$11 AND o.terms_sha256=$12)`,
		int64(owner), operation, key, int64(id), fp, pendingFingerprint,
		current.Origin.HashRule, current.Origin.ManifestSHA256, current.Origin.ProfileID,
		current.Origin.EvidenceSHA256, current.Origin.TermsID, current.Origin.TermsSHA256)
	if err != nil {
		return safe(err)
	}

	if n != 1 {
		return command.ErrIntegrity
	}

	s.newFence = false
	return nil
}

// HasPendingAdmission distinguishes a queued business commit from a preflight or replay commit.
func (s *Store) HasPendingAdmission() bool {
	return s != nil && s.inserted > 0 && !s.newFence
}

func (s *Store) check(ctx context.Context) error {
	if s == nil {
		return command.ErrUnavailable
	}

	var valid bool
	if err := s.scope.Scan(ctx, s.pool, `SELECT current_setting('transaction_isolation')='read committed'`, nil, &valid); err != nil {
		return safe(err)
	}

	if !valid {
		return command.ErrUnavailable
	}

	return nil
}

func safe(err error) error {
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}

	return command.ErrUnavailable
}

func (s *Store) deleted(ctx context.Context, owner account.OwnerID, id int64, kind string) error {
	var deleted bool
	err := s.scope.Scan(ctx, s.pool, `SELECT EXISTS(SELECT 1 FROM trading_deleted_resources
WHERE owner_member_id=$1 AND target_type=$2 AND target_id=$3)`, []any{int64(owner), kind, id}, &deleted)
	if err != nil {
		return safe(err)
	}

	if deleted {
		return command.ErrDeleted
	}

	return nil
}
