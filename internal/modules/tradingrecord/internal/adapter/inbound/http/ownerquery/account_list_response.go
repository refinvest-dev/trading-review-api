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

const maxAccountPageBytes = 2 << 20

// Encode incrementally with per-item and total limits, before committing a success header.
func encodeAccountPage(ctx context.Context, page query.AccountPage, input owneradmission.AccountListQuery) ([]byte, error) {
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
		identity, err := strconv.ParseInt(item.ID, 10, 64)
		if err != nil || identity <= 0 || strconv.FormatInt(identity, 10) != item.ID ||
			item.Venue != "BINANCE" || (item.Status != "ACTIVE" && item.Status != "ARCHIVED") ||
			item.DisplayName == "" || item.CreatedAt.IsZero() || item.CreatedAt.Year() < 1 || item.CreatedAt.Year() > 9999 ||
			!withinResponseBudget(item.ID, item.Venue, item.DisplayName, item.Status) {
			return nil, query.ErrUnavailable
		}
		for _, char := range item.DisplayName {
			if unicode.IsControl(char) {
				return nil, query.ErrUnavailable
			}
		}
		if _, duplicate := seen[identity]; duplicate {
			return nil, query.ErrUnavailable
		}
		seen[identity] = struct{}{}

		created := item.CreatedAt.UTC().Round(0)
		if index > 0 && (previousTime.Before(created) || previousTime.Equal(created) && previousID <= identity) {
			return nil, query.ErrUnavailable
		}
		previousTime, previousID = created, identity
		encoded, err := json.Marshal(accountResponse{ID: item.ID, Venue: item.Venue, DisplayName: item.DisplayName, Status: item.Status, CreatedAt: created})
		if err != nil || len(encoded) > 16<<10 {
			return nil, query.ErrUnavailable
		}
		if index > 0 {
			data = append(data, ',')
		}
		if len(encoded) > maxAccountPageBytes-len(data) {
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
	if len(tail) > maxAccountPageBytes-len(data) {
		return nil, query.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return append(data, tail...), nil
}
