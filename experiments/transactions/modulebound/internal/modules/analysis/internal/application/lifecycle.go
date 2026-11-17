package application

import (
	"context"

	c "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/analysis/contract"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/analysis/internal/port"
	rc "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/contract"
)

type Service struct {
	store   port.Store
	access  rc.Access
	control rc.Control
}

func New(store port.Store, access rc.Access, control rc.Control) *Service {
	return &Service{
		store:   store,
		access:  access,
		control: control,
	}
}

func target(t c.Target) rc.Target {
	return rc.Target{
		Actor:   t.Actor,
		Account: t.Account,
		Book:    t.Book,
	}
}

func (s *Service) Publish(ctx context.Context, t c.Target, generation int64, id, revision string) error {
	if err := s.access.RequireRevision(ctx, target(t), generation, revision); err != nil {
		return err
	}

	return s.store.Publish(ctx, t, id, revision)
}

func (s *Service) Snapshot(ctx context.Context, t c.Target, request string) (int64, error) {
	if err := s.control.RequireDeletion(ctx, target(t), request); err != nil {
		return 0, err
	}

	return s.store.Snapshot(ctx, t, request)
}

func (s *Service) Purge(ctx context.Context, t c.Target, request string) error {
	if err := s.control.RequireDeletion(ctx, target(t), request); err != nil {
		return err
	}

	return s.store.Purge(ctx, t, request)
}
