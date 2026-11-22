package importing

import (
	"context"
	"errors"
	"reflect"
	"sort"

	"github.com/jackc/pgx/v5"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

func (s *Store) adoptArchives(ctx context.Context, inputs pinport.ArchiveInputs) error {
	artifacts := []pinport.Artifact{inputs.Manifest, inputs.Evidence, inputs.Terms}
	sort.Slice(artifacts, func(i, j int) bool { return artifacts[i].SHA256() < artifacts[j].SHA256() })
	for _, artifact := range artifacts {
		if _, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_import_pin_artifacts(content_sha256,content_bytes,byte_count)
VALUES($1,$2,$3) ON CONFLICT(content_sha256) DO NOTHING`,
			artifact.SHA256(), []byte(artifact.Raw()), artifact.Size()); err != nil {
			return safe(err)
		}
		var raw []byte
		var size int64
		err := s.scope.Scan(ctx, s.pool, `
SELECT CASE WHEN octet_length(content_bytes)<=$2 THEN content_bytes END,byte_count
FROM trading_import_pin_artifacts WHERE content_sha256=$1 FOR UPDATE`,
			[]any{artifact.SHA256(), pinport.MaxManifestBytes}, &raw, &size)
		if errors.Is(err, pgx.ErrNoRows) {
			// A collector can win the DO NOTHING-to-lock gap. Abort this unit;
			// the caller may explicitly retry the same key, never individual SQL.
			return command.ErrUnavailable
		}
		if err != nil {
			return safe(err)
		}
		if size != int64(artifact.Size()) || string(raw) != artifact.Raw() {
			return command.ErrIntegrity
		}
	}
	return nil
}

func (s *Store) insertOrigin(ctx context.Context, owner account.OwnerID, id importing.ID, o pinport.NativeOrigin) error {
	n, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_import_pin_origins
(session_id,owner_member_id,hash_rule_id,manifest_sha256,profile_id,approval_evidence_sha256,terms_snapshot_id,terms_sha256)
VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
		int64(id), int64(owner), o.HashRule, o.ManifestSHA256, o.ProfileID, o.EvidenceSHA256, o.TermsID, o.TermsSHA256)
	if err != nil {
		return safe(err)
	}
	if n != 1 {
		return command.ErrIntegrity
	}
	return nil
}

func sameCreationBinding(a, b persistence.ImportCreationReceipt) bool {
	return a.ID == b.ID && a.Owner == b.Owner && a.BookID == b.BookID && a.Origin == b.Origin &&
		a.SourceTimezone == b.SourceTimezone && a.ReviewTimezone == b.ReviewTimezone &&
		a.DeclaredPositionMode == b.DeclaredPositionMode && a.Pins.Policy() == b.Pins.Policy() &&
		a.Pins.VersionsJSON() == b.Pins.VersionsJSON() && reflect.DeepEqual(a.Pins.Versions(), b.Pins.Versions()) &&
		a.Status == b.Status && a.Generation == b.Generation && a.DeletionPending == b.DeletionPending &&
		a.Version == b.Version && a.CreatedAt.Equal(b.CreatedAt) && a.UpdatedAt.Equal(b.UpdatedAt)
}

func pinReadError(err error) error {
	if errors.Is(err, pinport.ErrUnsupportedProfile) {
		return command.ErrUnavailable // Unsupported stored profile is not proven corruption.
	}
	return command.ErrIntegrity
}
