package bookdeletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/postgres/deletionworkset"
)

const purgeSessionIDs = deletionworkset.CapturedSessionIDs

// primaryRows removes and then proves the absence of one scope's Record rows.
type primaryRows interface {
	Delete(context.Context, int64) error
	Absent(context.Context, int64) (bool, error)
}

func (s *Store) primaryPurgeRelations(ctx context.Context) (primaryRows, error) {
	rows, err := s.kind.primaryRows(ctx, s)
	if err != nil {
		return nil, unavailable(err)
	}
	return rows, nil
}

func (s *Store) purgePrimaryRows(ctx context.Context, requestID int64, recorded bool) error {
	rows, err := s.primaryPurgeRelations(ctx)
	if err != nil {
		return err
	}
	if !recorded {
		err := rows.Delete(ctx, requestID)
		if errors.Is(err, deletionworkset.ErrDependentRevision) {
			return bookdelete.ErrIntegrity
		}
		if err != nil {
			return unavailable(err)
		}
	}
	return s.verifyPrimaryMaterialAbsent(ctx, requestID, rows)
}

func (s *Store) verifyPrimaryMaterialAbsent(ctx context.Context, requestID int64, rows primaryRows) error {
	absent, err := rows.Absent(ctx, requestID)
	if err != nil {
		return unavailable(err)
	}
	if !absent {
		return bookdelete.ErrIntegrity
	}
	return nil
}
