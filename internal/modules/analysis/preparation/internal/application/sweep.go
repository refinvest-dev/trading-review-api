package application

import (
	"context"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/preparation"
)

// Sweep removes the temporary files of Revisions that no writer holds. A live writer holds its Revision's
// shared lock, so the age of a file is not consulted.
func (s *Service) Sweep(ctx context.Context) (int, error) {
	removed := 0
	err := s.dependencies.Files.ListUnfinished(ctx, func(revisionID string) error {
		_, err := s.dependencies.Guard.WhenIdle(ctx, revisionID, func() error {
			n, err := s.dependencies.Files.RemoveTemporaries(ctx, revisionID)
			removed += n
			return err
		})
		return err
	})
	if err != nil {
		if cause := ctx.Err(); cause != nil {
			return removed, cause
		}
		return removed, contract.ErrUnavailable
	}

	return removed, nil
}
