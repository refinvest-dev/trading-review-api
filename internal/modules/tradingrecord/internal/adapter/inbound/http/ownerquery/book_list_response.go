package ownerquery

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"time"
	"unicode"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
)

const maxBookPageBytes = 2 << 20

// A success header is written only after the bounded, validated page has been assembled.
func encodeBookPage(ctx context.Context, page query.BookPage, input owneradmission.BookListQuery) ([]byte, error) {
	parent, err := strconv.ParseInt(input.AccountID, 10, 64)
	if err != nil || parent <= 0 || strconv.FormatInt(parent, 10) != input.AccountID {
		return nil, query.ErrUnavailable
	}
	if input.Page < 0 || input.Page > math.MaxInt32 || input.Size < 1 || input.Size > 100 ||
		page.Page != input.Page || page.Size != input.Size || page.Total < 0 {
		return nil, query.ErrUnavailable
	}

	offset := input.Page * int64(input.Size)
	expected := min(int64(input.Size), max(int64(0), page.Total-offset))
	if int64(len(page.Items)) != expected {
		return nil, query.ErrUnavailable
	}

	data := make([]byte, 0, 1024)
	data = append(data, `{"items":[`...)
	seen := make(map[int64]struct{}, len(page.Items))
	var previousTime time.Time
	var previousID int64
	for index, item := range page.Items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		view, identity, err := bookListResponse(item, input.AccountID)
		if err != nil {
			return nil, err
		}
		if _, duplicate := seen[identity]; duplicate {
			return nil, query.ErrUnavailable
		}
		seen[identity] = struct{}{}

		created := view.CreatedAt
		if index > 0 && (previousTime.Before(created) || previousTime.Equal(created) && previousID <= identity) {
			return nil, query.ErrUnavailable
		}
		previousTime, previousID = created, identity

		encoded, err := json.Marshal(view)
		if err != nil || len(encoded) > 16<<10 {
			return nil, query.ErrUnavailable
		}
		if index > 0 {
			data = append(data, ',')
		}
		if len(encoded) > maxBookPageBytes-len(data) {
			return nil, query.ErrUnavailable
		}
		data = append(data, encoded...)
	}

	tail := make([]byte, 0, 96)
	tail = append(tail, `],"page":`...)
	tail = strconv.AppendInt(tail, page.Page, 10)
	tail = append(tail, `,"size":`...)
	tail = strconv.AppendInt(tail, int64(page.Size), 10)
	tail = append(tail, `,"total":`...)
	tail = strconv.AppendInt(tail, page.Total, 10)
	tail = append(tail, '}')
	if len(tail) > maxBookPageBytes-len(data) {
		return nil, query.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return append(data, tail...), nil
}

func bookListResponse(item query.Book, parent string) (bookResponse, int64, error) {
	identity, err := strconv.ParseInt(item.ID, 10, 64)
	if err != nil || identity <= 0 || strconv.FormatInt(identity, 10) != item.ID || item.AccountID != parent {
		return bookResponse{}, 0, query.ErrUnavailable
	}
	if item.Venue != "BINANCE" || item.ProductFamily != "LINEAR_PERPETUAL" ||
		item.PositionMode != "ONE_WAY" || item.SettlementAsset != "USDT" ||
		(item.Status != "ACTIVE" && item.Status != "ARCHIVED") {
		return bookResponse{}, 0, query.ErrUnavailable
	}

	created := item.CreatedAt.UTC().Round(0)
	if item.ReviewTimezone == "" || item.CreatedAt.IsZero() || created.Year() < 1 || created.Year() > 9999 ||
		!withinResponseBudget(item.ID, item.AccountID, item.Venue, item.ProductFamily,
			item.PositionMode, item.SettlementAsset, item.ReviewTimezone, item.Status) {
		return bookResponse{}, 0, query.ErrUnavailable
	}
	for _, char := range item.ReviewTimezone {
		if unicode.IsControl(char) {
			return bookResponse{}, 0, query.ErrUnavailable
		}
	}

	return bookResponse{
		ID: item.ID, TradingAccountID: item.AccountID, Venue: item.Venue,
		ProductFamily: item.ProductFamily, PositionMode: item.PositionMode,
		SettlementAsset: item.SettlementAsset, ReviewTimezone: item.ReviewTimezone,
		Status: item.Status, CreatedAt: created,
	}, identity, nil
}
