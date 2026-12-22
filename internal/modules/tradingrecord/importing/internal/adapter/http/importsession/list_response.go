package importsession

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strconv"
	"time"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

const pageStart = `{"items":[`

type encodedSessionPage struct {
	items  [][]byte
	tail   []byte
	length int
}

// Stage individual DTOs before writing status to validate the entire page and its size.
// Keeping the chunks avoids allocating a second contiguous copy of the page.
func encodeSessionPage(
	ctx context.Context, page query.Page, input owneradmission.ImportSessionListQuery, limit int,
) (encodedSessionPage, error) {
	if !canonicalID(input.BookID) || input.Page < 0 || input.Page > query.MaxPage ||
		input.Size < 1 || input.Size > query.MaxPageSize || page.Page != input.Page ||
		page.Size != input.Size || page.Total < 0 || page.Items == nil {
		return encodedSessionPage{}, query.ErrIntegrity
	}
	expected := min(int64(input.Size), max(page.Total-input.Page*int64(input.Size), 0))
	if int64(len(page.Items)) != expected {
		return encodedSessionPage{}, query.ErrIntegrity
	}

	tail := make([]byte, 0, 64)
	tail = append(tail, `],"page":`...)
	tail = strconv.AppendInt(tail, page.Page, 10)
	tail = append(tail, `,"size":`...)
	tail = strconv.AppendInt(tail, int64(page.Size), 10)
	tail = append(tail, `,"total":`...)
	tail = strconv.AppendInt(tail, page.Total, 10)
	tail = append(tail, '}')

	length := len(pageStart) + len(tail) + max(len(page.Items)-1, 0)
	if length > limit {
		return encodedSessionPage{}, query.ErrUnavailable
	}
	encoded := make([][]byte, 0, len(page.Items))
	seen := make(map[string]struct{}, len(page.Items))
	var previousTime time.Time
	var previousID int64

	for i, item := range page.Items {
		if err := ctx.Err(); err != nil {
			return encodedSessionPage{}, err
		}
		id, err := strconv.ParseInt(item.ID, 10, 64)
		if err != nil || item.TradingBookID != input.BookID {
			return encodedSessionPage{}, query.ErrIntegrity
		}
		if _, duplicate := seen[item.ID]; duplicate ||
			i > 0 && (previousTime.Before(item.CreatedAt) || previousTime.Equal(item.CreatedAt) && previousID <= id) {
			return encodedSessionPage{}, query.ErrIntegrity
		}
		seen[item.ID] = struct{}{}
		previousID, previousTime = id, item.CreatedAt

		data, err := marshalListSession(item)
		if err != nil {
			return encodedSessionPage{}, err
		}
		if len(data) > limit-length {
			return encodedSessionPage{}, query.ErrUnavailable
		}
		length += len(data)
		encoded = append(encoded, data)
	}

	return encodedSessionPage{items: encoded, tail: tail, length: length}, nil
}

func marshalListSession(view query.SessionView) ([]byte, error) {
	dto, err := toResponse(view)
	if err != nil {
		return nil, err
	}

	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	// This DTO is served as application/json with nosniff. HTML escaping can
	// multiply a large quality report's wire size.
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(dto); err != nil {
		return nil, query.ErrIntegrity
	}

	data := buffer.Bytes()
	return data[:len(data)-1], nil // Encode writes a trailing newline.
}

func (p encodedSessionPage) write(ctx context.Context, w io.Writer) {
	if _, err := io.WriteString(w, pageStart); err != nil {
		return
	}
	for i, item := range p.items {
		if ctx.Err() != nil {
			return
		}
		if i > 0 {
			if _, err := io.WriteString(w, ","); err != nil {
				return
			}
		}
		if _, err := w.Write(item); err != nil {
			return
		}
	}
	if ctx.Err() == nil {
		w.Write(p.tail)
	}
}
