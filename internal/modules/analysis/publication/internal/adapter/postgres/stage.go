package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	result "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/port"
)

// stageParts are the tables below the header of a result.
var stageParts = []string{
	"trading_analysis_result_chunks", "trading_analysis_result_metrics",
	"trading_analysis_result_memberships", "trading_analysis_result_units",
	"trading_analysis_result_pairs",
}

// DropStage removes the rows of a stage that was not sealed. The Dispatch lock of the caller keeps the header from
// changing between the statements.
func (s *Store) DropStage(ctx context.Context, runID int64) error {
	for _, table := range stageParts {
		if _, err := s.scope.Exec(ctx, s.pool, `DELETE FROM `+table+` WHERE run_id=$1 AND EXISTS (
  SELECT 1 FROM trading_analysis_results WHERE run_id=$1 AND status='STAGING')`, runID); err != nil {
			return err
		}
	}
	_, err := s.scope.Exec(ctx, s.pool,
		`DELETE FROM trading_analysis_results WHERE run_id=$1 AND status='STAGING'`, runID)

	return err
}

func (s *Store) AddStage(ctx context.Context, stage port.Stage, at time.Time) error {
	return s.one(ctx, `
INSERT INTO trading_analysis_results (run_id,result_id,status,claim_epoch,payload_id,byte_size,payload_sha256,
  result_hash,evidence_hash,counts_json,section_digests_json,result_schema_version,
  result_hash_specification_version,created_at)
VALUES ($1,$2,'STAGING',$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		stage.RunID, stage.ResultID, stage.ClaimEpoch, stage.PayloadID, stage.ByteSize, stage.PayloadSHA256,
		stage.ResultHash, stage.EvidenceHash, stage.CountsJSON, stage.SectionDigestsJSON, stage.ResultSchemaVersion,
		stage.ResultHashSpecification, at)
}

func (s *Store) AddChunks(ctx context.Context, runID int64, first int, chunks [][]byte) error {
	_, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_analysis_result_chunks (run_id,ordinal,content)
SELECT $1,$2::integer+c.position::integer-1,c.content
FROM unnest($3::bytea[]) WITH ORDINALITY AS c(content,position)`, runID, first, chunks)

	return err
}

func (s *Store) AddMetric(ctx context.Context, runID int64, metric result.MetricProjection) error {
	return s.one(ctx, `INSERT INTO trading_analysis_result_metrics (run_id,metric_id,projection_json) VALUES ($1,$2,$3)`,
		runID, metric.ID, metric.JSON)
}

func (s *Store) AddMemberships(ctx context.Context, runID int64, memberships []result.Membership) error {
	size := len(memberships)
	ids, metrics, roles, units := make([]string, size), make([]string, size), make([]string, size), make([]string, size)
	keys, reasons := make([][]byte, size), make([]pgtype.Text, size)
	for i, m := range memberships {
		ids[i], metrics[i], roles[i], units[i] = m.ID, m.MetricID, m.Role, m.UnitID
		keys[i], reasons[i] = result.SortKey(m.ID), text(m.ExclusionReason)
	}
	_, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_analysis_result_memberships
  (run_id,membership_id,sort_key,metric_id,role,review_unit_id,exclusion_reason)
SELECT $1,m.* FROM unnest($2::text[],$3::bytea[],$4::text[],$5::text[],$6::text[],$7::text[]) AS m`,
		runID, ids, keys, metrics, roles, units, reasons)

	return err
}

func (s *Store) AddUnits(ctx context.Context, runID int64, units []result.Unit) error {
	ids, keys, classified := make([]string, len(units)), make([][]byte, len(units)), make([]bool, len(units))
	for i, unit := range units {
		ids[i], keys[i], classified[i] = unit.ID, result.SortKey(unit.ID), unit.Classified
	}
	_, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_analysis_result_units (run_id,review_unit_id,sort_key,classified)
SELECT $1,u.* FROM unnest($2::text[],$3::bytea[],$4::boolean[]) AS u`, runID, ids, keys, classified)

	return err
}

func (s *Store) AddPairs(ctx context.Context, runID int64, first int, pairs []string) error {
	_, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_analysis_result_pairs (run_id,ordinal,pair_json)
SELECT $1,$2::integer+p.position::integer-1,p.pair
FROM unnest($3::text[]) WITH ORDINALITY AS p(pair,position)`, runID, first, pairs)

	return err
}

func (s *Store) SealStage(ctx context.Context, runID, claimEpoch int64) error {
	return s.one(ctx, `
UPDATE trading_analysis_results SET status='SEALED' WHERE run_id=$1 AND claim_epoch=$2 AND status='STAGING'`,
		runID, claimEpoch)
}

func (s *Store) LoadSealed(ctx context.Context, runID int64) (port.Stage, bool, error) {
	stage := port.Stage{RunID: runID}
	err := s.scope.Scan(ctx, s.pool, `
SELECT result_id,claim_epoch,payload_id,byte_size,payload_sha256,result_hash,evidence_hash,counts_json,
  section_digests_json,result_schema_version,result_hash_specification_version
FROM trading_analysis_results WHERE run_id=$1 AND status='SEALED'`, []any{runID},
		&stage.ResultID, &stage.ClaimEpoch, &stage.PayloadID, &stage.ByteSize, &stage.PayloadSHA256, &stage.ResultHash,
		&stage.EvidenceHash, &stage.CountsJSON, &stage.SectionDigestsJSON, &stage.ResultSchemaVersion,
		&stage.ResultHashSpecification)
	if errors.Is(err, pgx.ErrNoRows) {
		return port.Stage{}, false, nil
	}

	return stage, err == nil, err
}

func (s *Store) PublishStage(ctx context.Context, runID, claimEpoch int64, at time.Time) error {
	return s.one(ctx, `
UPDATE trading_analysis_results SET status='PUBLISHED',published_at=$3
WHERE run_id=$1 AND claim_epoch=$2 AND status='SEALED'`, runID, claimEpoch, at)
}
