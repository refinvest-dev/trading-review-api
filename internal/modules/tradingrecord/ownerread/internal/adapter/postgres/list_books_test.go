package postgres

import (
	"errors"
	"fmt"
	"testing"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
)

// bookItemRow is a row the query returns for a Book, and emptyBookRow is its row for an empty page.
func bookItemRow(id int64) bookListRow {
	row := emptyBookRow()
	row.itemData = fmt.Appendf(nil, `{"id":%d,"account_id":5,"owner_member_id":7,"status":"ACTIVE","created_at":"2026-01-01T00:00:00Z"}`, id)
	return row
}

func emptyBookRow() bookListRow {
	return bookListRow{
		readCommitted: true,
		parentData:    []byte(`{"id":5,"owner_member_id":7,"status":"ACTIVE"}`),
		total:         listTotal,
	}
}

func bookPageOf(t *testing.T, size int, rows ...bookListRow) *bookListPage {
	t.Helper()
	page := &bookListPage{size: size}
	for _, row := range rows {
		if err := page.add(row); err != nil {
			t.Fatal("valid row refused", err)
		}
	}

	return page
}

func TestBookListPageCollectsRows(t *testing.T) {
	full := bookPageOf(t, 2, bookItemRow(12), bookItemRow(11))
	if len(full.items) != 2 || full.items[0].View.ID != "12" || full.items[1].View.ID != "11" ||
		full.total != listTotal || !full.parent.found || full.parent.deleted || full.parent.scope.ID != 5 {
		t.Fatal(full)
	}
}

// PostgreSQL reports a missing row as NULL or as the JSON value null.
func TestBookListPageReadsMissingRows(t *testing.T) {
	for name, none := range map[string][]byte{"NULL": nil, "no bytes": {}, "JSON null": []byte("null")} {
		t.Run(name, func(t *testing.T) {
			row := emptyBookRow()
			row.itemData = none
			if page := bookPageOf(t, 2, row); len(page.items) != 0 || page.total != listTotal || !page.parent.found {
				t.Fatal(page)
			}

			row.parentData, row.parentDeleted = none, true
			if page := bookPageOf(t, 2, row); page.parent != (bookListParent{deleted: true}) {
				t.Fatal(page)
			}
		})
	}
}

func TestBookListPageRefusesUnexpectedRows(t *testing.T) {
	changed := func(change func(*bookListRow)) bookListRow {
		row := bookItemRow(10)
		change(&row)
		return row
	}
	item, empty := bookItemRow(12), emptyBookRow()

	for _, tc := range []struct {
		name   string
		before []bookListRow
		row    bookListRow
	}{
		{"other isolation", nil, changed(func(r *bookListRow) { r.readCommitted = false })},
		{"negative total", nil, changed(func(r *bookListRow) { r.total = -1 })},
		{"another total", []bookListRow{item}, changed(func(r *bookListRow) { r.total++ })},
		{"another parent", []bookListRow{item}, changed(func(r *bookListRow) { r.parentData = []byte(`{"id":6}`) })},
		{"item after an empty page", []bookListRow{empty}, item},
		{"second empty row", []bookListRow{empty}, empty},
		{"empty row after an item", []bookListRow{item}, empty},
		{"more items than the size", []bookListRow{item, bookItemRow(11)}, bookItemRow(10)},
		{"item without a parent", nil, changed(func(r *bookListRow) { r.parentData = nil })},
		{"item of a deleted parent", nil, changed(func(r *bookListRow) { r.parentDeleted = true })},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page := bookPageOf(t, 2, tc.before...)
			if err := page.add(tc.row); !errors.Is(err, query.ErrUnavailable) {
				t.Fatal(err)
			}
		})
	}
}

func TestBookListPageRefusesDamagedJSON(t *testing.T) {
	parent, item := bookItemRow(12), bookItemRow(12)
	parent.parentData = []byte(`{"id":"5"}`)
	item.itemData = []byte(`{"id":12,"created_at":"-infinity"}`)

	for name, row := range map[string]bookListRow{"parent": parent, "item": item} {
		t.Run(name, func(t *testing.T) {
			page := bookPageOf(t, 2)
			if err := page.add(row); err == nil || len(page.items) != 0 {
				t.Fatal(page, err)
			}
		})
	}
}
