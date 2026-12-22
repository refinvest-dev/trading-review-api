package booklist_test

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	bookcreation "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book"
	create "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/accountbook"
)

func TestBookMetadataReadMatrix(t *testing.T) {
	for _, parentStatus := range []string{"ACTIVE", "ARCHIVED"} {
		for _, status := range []string{"ACTIVE", "ARCHIVED"} {
			t.Run(parentStatus+"/"+status, func(t *testing.T) {
				h := setup(t)
				h.exec(t, "UPDATE trading_accounts SET status=$1 WHERE id=$2", parentStatus, parentID)
				h.exec(
					t,
					"UPDATE trading_books SET status=$1,latest_ledger_revision_id='4cf4eac1-e067-46e0-a028-392a5e899b5a' WHERE id=$2",
					status,
					bookID,
				)

				page, err := h.lister(t)(h.ctx, request(0, 20))
				if err != nil || page.Total != 1 || len(page.Items) != 1 {
					t.Fatal(page, err)
				}

				view, err := h.get(t, strconv.FormatInt(bookID, 10))
				if err != nil || !reflect.DeepEqual(view, page.Items[0]) || view.Status != status ||
					!view.CreatedAt.Equal(metadata) || view.DisplayName != "owner book" {
					t.Fatal("Get/List metadata disagree", page, view, err)
				}

				var gotStatus string
				var generation, version int64
				var pointer string
				err = h.pool.QueryRow(
					h.ctx,
					"SELECT status,deletion_generation,version,latest_ledger_revision_id::text FROM trading_books WHERE id=$1",
					bookID,
				).
					Scan(
						&gotStatus,
						&generation,
						&version,
						&pointer,
					)
				if err != nil ||
					gotStatus != status ||
					generation != 0 ||
					version != 0 ||
					pointer != "4cf4eac1-e067-46e0-a028-392a5e899b5a" {
					t.Fatal("metadata read changed stored state", err)
				}
			})
		}
	}
}

func TestBookMetadataDeletionWinsOverArchive(t *testing.T) {
	for _, mode := range []string{"parent tombstone", "parent failed", "book tombstone", "book pending"} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			h.exec(t, "UPDATE trading_accounts SET status='ARCHIVED' WHERE id=$1", parentID)
			h.exec(t, "UPDATE trading_books SET status='ARCHIVED' WHERE id=$1", bookID)

			switch mode {
			case "parent tombstone":
				h.exec(t, "INSERT INTO trading_deleted_resources VALUES($1,'TRADING_ACCOUNT',$2,1)", owner, parentID)
			case "parent failed":
				h.exec(t, "UPDATE trading_accounts SET status='DELETION_FAILED',deletion_generation=1 WHERE id=$1", parentID)
			case "book tombstone":
				h.exec(t, "INSERT INTO trading_deleted_resources VALUES($1,'TRADING_BOOK',$2,1)", owner, bookID)
			case "book pending":
				h.exec(t, "UPDATE trading_books SET status='DELETION_PENDING',deletion_generation=1 WHERE id=$1", bookID)
			}

			view, err := h.get(t, strconv.FormatInt(bookID, 10))
			if !errors.Is(err, query.ErrDeleted) || !reflect.DeepEqual(view, query.Book{}) {
				t.Fatal(view, err)
			}

			page, err := h.lister(t)(h.ctx, request(0, 20))
			if mode == "parent tombstone" || mode == "parent failed" {
				if !errors.Is(err, query.ErrDeleted) || !reflect.DeepEqual(page, query.BookPage{}) {
					t.Fatal(page, err)
				}
			} else if err != nil || page.Total != 0 || page.Items == nil || len(page.Items) != 0 {
				t.Fatal(page, err)
			}
		})
	}
}

func TestBookMetadataReadDoesNotPermitCreateOrReplay(t *testing.T) {
	for _, mode := range []string{"archived parent", "archived book"} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			accountbook.InstallAccountControls(t, h.ctx, h.pool, "../../../../../../migrations/tradingrecord/0003_account_controls.sql")
			accountbook.InstallBookCreationAuthority(t, h.ctx, h.pool)
			allocations := 0
			creator, err := bookcreation.NewCreator(h.pool, h.runner, bookcreation.CreationOptions{
				NextID: func(context.Context) (int64, error) {
					allocations++
					return 1001, nil
				},
				Now: func() time.Time { return metadata },
				AuthorizeOwner: func(ctx context.Context, owner string) (int64, error) {
					return 1, allowFixtureOwner(ctx, owner)
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			// Test-only V1-like mapping relation, not production migration/authority.
			h.exec(t, `CREATE TABLE trading_idempotency(
                owner_member_id bigint NOT NULL,operation_id text NOT NULL,request_key text NOT NULL,
                payload_fingerprint text NOT NULL,resource_id bigint,created_at timestamptz NOT NULL DEFAULT now(),
                PRIMARY KEY(owner_member_id,operation_id,request_key))`)
			cmd := create.Command{
				OwnerID:         strconv.FormatInt(owner, 10),
				AccountID:       strconv.FormatInt(parentID, 10),
				DisplayName:     "created",
				ProductFamily:   "LINEAR_PERPETUAL",
				PositionMode:    "ONE_WAY",
				SettlementAsset: "USDT",
				ReviewTimezone:  "UTC",
				Key:             "original-key",
			}

			created, err := creator(h.ctx, cmd)
			if err != nil {
				t.Fatal(err)
			}

			if mode == "archived parent" {
				h.exec(t, "UPDATE trading_accounts SET status='ARCHIVED' WHERE id=$1", parentID)
			}
			if mode == "archived book" {
				h.exec(t, "UPDATE trading_books SET status='ARCHIVED' WHERE id::text=$1", created.ID)
			}

			if _, err := h.get(t, created.ID); err != nil {
				t.Fatal("metadata not allowed", err)
			}

			page, err := h.lister(t)(h.ctx, request(0, 20))
			if err != nil || page.Total != 2 {
				t.Fatal(page, err)
			}

			result, err := creator(h.ctx, cmd)
			if !errors.Is(err, create.ErrDeleted) || !reflect.DeepEqual(result, create.Result{}) || allocations != 1 {
				t.Fatal("metadata permission changed creation replay", result, err, allocations)
			}

			if mode == "archived parent" {
				cmd.Key = "new-key"
				if _, err := creator(h.ctx, cmd); !errors.Is(err, create.ErrDeleted) {
					t.Fatal("new creation under archived parent", err)
				}
			}
		})
	}
}
