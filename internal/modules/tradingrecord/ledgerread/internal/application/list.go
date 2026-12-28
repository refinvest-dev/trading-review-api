package application

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ledgerrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ledgerread/internal/port"
)

func NewList(withTx WithReader) ledgerrevision.List {
	return func(ctx context.Context, query ledgerrevision.ListQuery) (ledgerrevision.Page, error) {
		owner, ownerOK := positiveID(query.OwnerID)
		book, bookOK := positiveID(query.BookID)
		if !ownerOK || !bookOK || query.Page < 0 || query.Page > ledgerrevision.MaxPage ||
			query.Size < 1 || query.Size > ledgerrevision.MaxPageSize {
			return ledgerrevision.Page{}, ledgerrevision.ErrInvalidArgument
		}

		var stored []port.Stored
		var total int64
		offset := query.Page * int64(query.Size)
		err := withTx(ctx, func(ctx context.Context, reader port.Reader) error {
			var err error
			stored, total, err = reader.ListByBookID(ctx, ident.OwnerID(owner), ident.BookID(book), offset, query.Size)
			return err
		})
		if err != nil {
			return ledgerrevision.Page{}, err
		}
		if expected := min(int64(query.Size), max(total-offset, 0)); total < 0 || int64(len(stored)) != expected {
			return ledgerrevision.Page{}, ledgerrevision.ErrIntegrity
		}

		items := make([]ledgerrevision.Revision, 0, len(stored))
		for i, row := range stored {
			if row.Revision.TradingBookID != query.BookID ||
				i > 0 && row.Revision.RevisionNumber >= items[i-1].RevisionNumber {
				return ledgerrevision.Page{}, ledgerrevision.ErrIntegrity
			}
			revision, err := complete(row)
			if err != nil {
				return ledgerrevision.Page{}, err
			}
			items = append(items, revision)
		}

		return ledgerrevision.Page{Items: items, Page: query.Page, Size: query.Size, Total: total}, nil
	}
}
