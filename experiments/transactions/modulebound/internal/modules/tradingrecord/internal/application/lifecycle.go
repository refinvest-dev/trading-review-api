package application

import (
	"context"

	c "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/contract"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/internal/port"
)

type Service struct{ store port.Store }

func New(store port.Store) *Service { return &Service{store: store} }

func (s *Service) fence(ctx context.Context, target c.Target) (port.Fence, error) {
	f, err := s.store.Lock(ctx, target)
	if err != nil {
		return f, err
	}

	if f.Owner != target.Actor {
		return f, c.ErrDenied
	}

	return f, nil
}

func (s *Service) active(ctx context.Context, target c.Target, generation int64) error {
	f, err := s.fence(ctx, target)
	if err != nil {
		return err
	}

	if f.AccountBlocked || f.BookBlocked {
		return c.ErrBlocked
	}
	if f.Generation != generation {
		return c.ErrStale
	}

	return nil
}

func (s *Service) Publish(ctx context.Context, target c.Target, generation int64, id string) error {
	if err := s.active(ctx, target, generation); err != nil {
		return err
	}

	return s.store.InsertRevision(ctx, target, id)
}

func (s *Service) RequireRevision(
	ctx context.Context,
	target c.Target,
	generation int64,
	revision string,
) error {
	if err := s.active(ctx, target, generation); err != nil {
		return err
	}

	ok, err := s.store.HasRevision(ctx, target, revision)
	if err != nil {
		return err
	}

	if !ok {
		return c.ErrDenied
	}

	return nil
}

func (s *Service) Begin(ctx context.Context, target c.Target, request string) error {
	f, err := s.fence(ctx, target)
	if err != nil {
		return err
	}

	if f.AccountBlocked || f.BookBlocked {
		return c.ErrBlocked
	}

	return s.store.BlockAndSnapshot(ctx, target, request)
}

func (s *Service) RequireDeletion(ctx context.Context, target c.Target, request string) error {
	f, err := s.fence(ctx, target)
	if err != nil {
		return err
	}

	if !f.BookBlocked {
		return c.ErrNoDeletion
	}

	ok, err := s.store.HasDeletion(ctx, target, request, f.Generation)
	if err != nil {
		return err
	}

	if !ok {
		return c.ErrNoDeletion
	}

	return nil
}

func (s *Service) Seal(ctx context.Context, target c.Target, request string, count int64) error {
	if err := s.RequireDeletion(ctx, target, request); err != nil {
		return err
	}

	return s.store.Seal(ctx, target, request, count)
}

func (s *Service) DeleteRaw(ctx context.Context, target c.Target, generation int64) error {
	if err := s.active(ctx, target, generation); err != nil {
		return err
	}

	return s.store.DeleteRaw(ctx, target)
}
