package artifactdeletion

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence/deletion"
)

type runInventory struct {
	affected      []string
	unresolved    []string
	failSession   bool
	needsRecovery bool
}

func (s *Store) lockRuns(ctx context.Context, cmd artifactdelete.Command, target deletion.RawArtifactDeletionTarget) (runInventory, error) {
	inventory := runInventory{affected: []string{}, unresolved: []string{}}
	foundHead := false

	err := s.scope.ReadRows(ctx, s.pool, `
SELECT id::text,owner_member_id,trading_book_id,deletion_generation,input_json->'artifacts'
FROM trading_normalization_runs WHERE import_session_id=$1 ORDER BY id FOR UPDATE`,
		[]any{target.SessionID}, func(rows pgx.Rows) error {
			for rows.Next() {
				var id string
				var owner, bookID, generation int64
				var input []byte
				if err := rows.Scan(&id, &owner, &bookID, &generation, &input); err != nil {
					return err
				}
				if owner != cmd.OwnerID || bookID != target.BookID || generation < 0 {
					return artifactdelete.ErrIntegrity
				}

				usesArtifact, known := artifactMembership(input, cmd.ArtifactID, target.Role)
				switch {
				case !known:
					inventory.unresolved = append(inventory.unresolved, id)
				case usesArtifact:
					inventory.affected = append(inventory.affected, id)
				}
				if target.ActiveRunID != nil && *target.ActiveRunID == id {
					foundHead = true
					inventory.failSession = usesArtifact || !known
				}
			}

			return nil
		})
	if err != nil {
		if errors.Is(err, artifactdelete.ErrIntegrity) {
			return runInventory{}, err
		}
		return runInventory{}, storageError(err)
	}

	if target.SessionStatus == "VALIDATING" && !foundHead {
		// A legacy head without a usable binding cannot continue reading the source.
		inventory.failSession = true
		inventory.needsRecovery = true
		if target.ActiveRunID != nil {
			inventory.unresolved = append(inventory.unresolved, *target.ActiveRunID)
		}
	}
	inventory.needsRecovery = inventory.needsRecovery || len(inventory.unresolved) != 0

	return inventory, nil
}

// Core persists numeric artifact IDs in input_json. Missing or ambiguous
// descriptors cannot prove that a Run is independent of the deleted input.
func artifactMembership(input []byte, targetID int64, targetRole string) (usesArtifact, known bool) {
	var descriptors []struct {
		ID   int64  `json:"artifactId"`
		Role string `json:"role"`
	}
	if json.Unmarshal(input, &descriptors) != nil || len(descriptors) == 0 || len(descriptors) > 2 {
		return false, false
	}
	if len(descriptors) == 2 && (descriptors[0].ID == descriptors[1].ID || descriptors[0].Role == descriptors[1].Role) {
		return false, false
	}

	for _, descriptor := range descriptors {
		if descriptor.ID <= 0 || !rawRole(descriptor.Role) {
			return false, false
		}
		if descriptor.ID == targetID {
			if descriptor.Role != targetRole {
				return false, false
			}
			usesArtifact = true
		}
	}

	return usesArtifact, true
}
