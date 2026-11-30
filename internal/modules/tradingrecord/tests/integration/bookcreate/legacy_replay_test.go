package bookcreate_test

import (
	"errors"
	"testing"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
)

const legacyZone = "SystemV/EST5"

// Fixed from the existing six-field, UTF-8, length-prefixed Core fingerprint for request() with legacyZone.
const legacyFingerprint = "d944234717358ddd15cdc16a4ceb6e47498462dbf7484d52d15cb600bd3e855a"

func TestBookRetainedLegacyTimezoneReplay(t *testing.T) {
	for _, mode := range []string{"exact replay", "new key", "changed payload", "parent archived", "book deleted", "different stored timezone", "different owner", "corrupt metadata"} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			cmd := request()
			cmd.ReviewTimezone = legacyZone
			h.exec(t, `INSERT INTO trading_books
  (id,account_id,owner_member_id,venue,display_name,product_family,position_mode,settlement_asset,review_timezone,status,created_at,updated_at)
  VALUES(901,$1,$2,'BINANCE','current name','LINEAR_PERPETUAL','ONE_WAY','USDT',$3,'ACTIVE',$4,$4)`, parentID, owner, legacyZone, metadata)
			id := int64(901)
			if mode == "different owner" {
				id = 302
			}
			h.exec(t, `INSERT INTO trading_idempotency(owner_member_id,operation_id,request_key,payload_fingerprint,resource_id)
  VALUES($1,'createTradingBook',$2,$3,$4)`, owner, cmd.Key, legacyFingerprint, id)

			var want error
			switch mode {
			case "new key":
				cmd.Key = "fresh-key"
				want = command.ErrInvalidTimezone
			case "changed payload":
				cmd.DisplayName = "changed"
				want = command.ErrConflict
			case "parent archived":
				h.exec(t, "UPDATE trading_accounts SET status='ARCHIVED' WHERE id=$1", parentID)
				cmd.DisplayName = "changed"
				want = command.ErrDeleted
			case "book deleted":
				h.exec(t, "INSERT INTO trading_deleted_resources VALUES($1,'TRADING_BOOK',901,1)", owner)
				want = command.ErrDeleted
			case "different stored timezone":
				h.exec(t, "UPDATE trading_books SET review_timezone='UTC' WHERE id=901")
				want = command.ErrIntegrity
			case "different owner":
				want = command.ErrIntegrity
			case "corrupt metadata":
				h.exec(t, "UPDATE trading_books SET updated_at=created_at-interval '1 second' WHERE id=901")
				want = command.ErrIntegrity
			}

			got, err := h.service(t, nil).Execute(h.ctx, cmd)
			if !errors.Is(err, want) {
				t.Fatalf("legacy replay error = %v, want %v", err, want)
			}
			if want == nil {
				if got.ID != "901" || got.ReviewTimezone != legacyZone || got.DisplayName != "current name" || !got.CreatedAt.Equal(metadata) {
					t.Fatalf("legacy metadata changed: %+v", got)
				}
			} else if got != (command.Result{}) {
				t.Fatalf("legacy rejection exposed state: %+v", got)
			}
			if h.ids.Load() != 1000 || h.count(t, "SELECT count(*) FROM trading_books") != 3 ||
				h.count(t, "SELECT count(*) FROM trading_idempotency WHERE payload_fingerprint=$1 AND resource_id=$2", legacyFingerprint, id) != 1 ||
				h.count(t, "SELECT count(*) FROM trading_idempotency") != 1 {
				t.Fatal("legacy replay allocated or modified persisted state")
			}
		})
	}
}
