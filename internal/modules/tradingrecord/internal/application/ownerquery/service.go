package ownerquery

import (
	"context"
	"errors"
	"strconv"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

type Service struct{ reader persistence.OwnerReader }

func New(reader persistence.OwnerReader) *Service { return &Service{reader: reader} }

func parse(request query.Request) (account.OwnerID, int64, error) {
	owner, err := strconv.ParseInt(request.OwnerID, 10, 64)
	if err != nil || owner <= 0 || strconv.FormatInt(owner, 10) != request.OwnerID {
		return 0, 0, query.ErrInvalidArgument
	}

	id, err := strconv.ParseInt(request.ResourceID, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != request.ResourceID {
		return 0, 0, query.ErrInvalidArgument
	}

	return account.OwnerID(owner), id, nil
}

func accessError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, account.ErrNotOwned):
		return query.ErrNotFound
	case errors.Is(err, account.ErrDeleted):
		return query.ErrDeleted
	default:
		return query.ErrUnavailable
	}
}

func (s *Service) Account(ctx context.Context, request query.Request) (query.Account, error) {
	owner, id, err := parse(request)
	if err != nil {
		return query.Account{}, err
	}

	if s == nil || s.reader == nil {
		return query.Account{}, query.ErrUnavailable
	}

	snapshot, err := s.reader.Account(ctx, owner, account.ID(id))
	if err != nil {
		return query.Account{}, err
	}

	if snapshot.Deleted {
		return query.Account{}, query.ErrDeleted
	}
	if !snapshot.Found {
		return query.Account{}, query.ErrNotFound
	}
	if snapshot.Scope.ID != account.ID(id) {
		return query.Account{}, query.ErrUnavailable
	}

	if err = accessError(snapshot.Scope.RequireRead(owner)); err != nil {
		return query.Account{}, err
	}

	return snapshot.View, nil
}

func (s *Service) Book(ctx context.Context, request query.Request) (query.Book, error) {
	owner, id, err := parse(request)
	if err != nil {
		return query.Book{}, err
	}

	if s == nil || s.reader == nil {
		return query.Book{}, query.ErrUnavailable
	}

	snapshot, err := s.reader.Book(ctx, owner, book.ID(id))
	if err != nil {
		return query.Book{}, err
	}

	if snapshot.Deleted {
		return query.Book{}, query.ErrDeleted
	}
	if !snapshot.Found {
		return query.Book{}, query.ErrNotFound
	}
	if snapshot.Scope.ID != book.ID(id) || snapshot.Scope.Owner != owner {
		return query.Book{}, query.ErrNotFound
	}
	if snapshot.ParentDeleted {
		return query.Book{}, query.ErrDeleted
	}
	if !snapshot.ParentFound {
		return query.Book{}, query.ErrUnavailable
	}

	if err = accessError(snapshot.Scope.RequireRead(owner, snapshot.Parent)); err != nil {
		return query.Book{}, err
	}

	return snapshot.View, nil
}
