package bookdeletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/deletionworkset"
)

const purgeSessionIDs = deletionworkset.CapturedSessionIDs

func (s *Store) primaryPurgeRelations(ctx context.Context) (deletionworkset.BookPrimaryRows, error) {
	rows, err := deletionworkset.BookPrimary(ctx, s.pool, s.scope)
	if err != nil {
		return deletionworkset.BookPrimaryRows{}, unavailable(err)
	}
	return rows, nil
}

func (s *Store) purgePrimaryRows(ctx context.Context, requestID int64, recorded bool) error {
	rows, err := s.primaryPurgeRelations(ctx)
	if err != nil {
		return err
	}
	if !recorded {
		if err := rows.Delete(ctx, requestID); err != nil {
			return unavailable(err)
		}
	}
	return s.verifyPrimaryMaterialAbsent(ctx, requestID, rows)
}

func (s *Store) verifyPrimaryMaterialAbsent(ctx context.Context, requestID int64, rows deletionworkset.BookPrimaryRows) error {
	absent, err := rows.Absent(ctx, requestID)
	if err != nil {
		return unavailable(err)
	}
	if !absent {
		return bookdelete.ErrIntegrity
	}
	return nil
}
