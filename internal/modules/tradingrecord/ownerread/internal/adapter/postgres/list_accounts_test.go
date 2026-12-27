package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
)

const listTotal int64 = 5

// accountItemRow is a row the query returns for an Account, and emptyAccountRow is its row for an empty page.
func accountItemRow(id int64) accountListRow {
	return accountListRow{
		readCommitted: true,
		total:         listTotal,
		id:            pgtype.Int8{Int64: id, Valid: true},
		owner:         pgtype.Int8{Int64: 7, Valid: true},
		generation:    pgtype.Int8{Valid: true},
		venue:         pgtype.Text{String: "BINANCE", Valid: true},
		name:          pgtype.Text{String: "account", Valid: true},
		status:        pgtype.Text{String: "ACTIVE", Valid: true},
		createdAt:     pgtype.Timestamptz{Time: time.Unix(1794096000, 0), Valid: true},
	}
}

func emptyAccountRow() accountListRow {
	return accountListRow{readCommitted: true, total: listTotal}
}

func accountPageOf(t *testing.T, size int, rows ...accountListRow) *accountListPage {
	t.Helper()
	page := &accountListPage{size: size}
	for _, row := range rows {
		if err := page.add(row); err != nil {
			t.Fatal("valid row refused", err)
		}
	}

	return page
}

func TestAccountListPageCollectsRows(t *testing.T) {
	full := accountPageOf(t, 2, accountItemRow(12), accountItemRow(11))
	if len(full.items) != 2 || full.items[0].View.ID != "12" || full.items[1].View.ID != "11" || full.total != listTotal {
		t.Fatal(full)
	}

	empty := accountPageOf(t, 2, emptyAccountRow())
	if len(empty.items) != 0 || empty.total != listTotal {
		t.Fatal(empty)
	}
}

func TestAccountListPageRefusesUnexpectedRows(t *testing.T) {
	changed := func(change func(*accountListRow)) accountListRow {
		row := accountItemRow(10)
		change(&row)
		return row
	}
	item, empty := accountItemRow(12), emptyAccountRow()

	for _, tc := range []struct {
		name   string
		before []accountListRow
		row    accountListRow
	}{
		{"other isolation", nil, changed(func(r *accountListRow) { r.readCommitted = false })},
		{"negative total", nil, changed(func(r *accountListRow) { r.total = -1 })},
		{"another total", []accountListRow{item}, changed(func(r *accountListRow) { r.total++ })},
		{"item after an empty page", []accountListRow{empty}, item},
		{"second empty row", []accountListRow{empty}, empty},
		{"empty row after an item", []accountListRow{item}, empty},
		{"more items than the size", []accountListRow{item, accountItemRow(11)}, accountItemRow(10)},
		{"endless time", nil, changed(func(r *accountListRow) { r.createdAt.InfinityModifier = pgtype.Infinity })},
		{"time before every time", nil, changed(func(r *accountListRow) { r.createdAt.InfinityModifier = pgtype.NegativeInfinity })},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page := accountPageOf(t, 2, tc.before...)
			if err := page.add(tc.row); !errors.Is(err, query.ErrUnavailable) {
				t.Fatal(err)
			}
		})
	}
}

// An Account has every column and an empty page has none, so a row between the two is damaged.
func TestAccountListPageRefusesPartialRows(t *testing.T) {
	for name, valid := range map[string]func(*accountListRow) *bool{
		"ID":         func(r *accountListRow) *bool { return &r.id.Valid },
		"owner":      func(r *accountListRow) *bool { return &r.owner.Valid },
		"venue":      func(r *accountListRow) *bool { return &r.venue.Valid },
		"name":       func(r *accountListRow) *bool { return &r.name.Valid },
		"status":     func(r *accountListRow) *bool { return &r.status.Valid },
		"generation": func(r *accountListRow) *bool { return &r.generation.Valid },
		"time":       func(r *accountListRow) *bool { return &r.createdAt.Valid },
	} {
		missing, alone := accountItemRow(10), emptyAccountRow()
		*valid(&missing), *valid(&alone) = false, true

		for kind, row := range map[string]accountListRow{"missing": missing, "alone": alone} {
			t.Run(name+" "+kind, func(t *testing.T) {
				page := accountPageOf(t, 2)
				if err := page.add(row); !errors.Is(err, query.ErrUnavailable) || len(page.items) != 0 {
					t.Fatal(page, err)
				}
			})
		}
	}
}
