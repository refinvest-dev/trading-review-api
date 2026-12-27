package accountlist_test

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/testsupport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func TestAccountListMetadataVisibilityAndPagination(t *testing.T) {
	h := setup(t)
	h.add(t, 9007199254740995, "ACTIVE", storedTime)
	h.add(t, 9007199254740996, "ARCHIVED", storedTime)
	h.add(t, 9007199254740997, "ACTIVE", storedTime.Add(time.Hour))
	h.add(t, 9007199254740998, "DELETION_PENDING", storedTime)
	h.add(t, 9007199254740999, "DELETION_FAILED", storedTime)
	h.add(t, 9007199254741000, "ACTIVE", storedTime)
	h.exec(
		t,
		`INSERT INTO trading_deleted_resources VALUES($1,'TRADING_ACCOUNT',9007199254741000,1),($2,'TRADING_ACCOUNT',9007199254740995,2),($1,'TRADING_BOOK',9007199254740996,3)`,
		owner,
		owner+1,
	)
	execute := h.module(t, allowFixtureOwner)
	all := []string{"9007199254740997", "9223372036854775806", "9007199254740996", "9007199254740995"}

	for _, tc := range []struct {
		name string
		page int64
		size int32
		want []string
	}{
		{"first", 0, 2, all[:2]}, {"last", 1, 3, all[3:]}, {"all", 0, 100, all},
		{"out of range", 2, 2, []string{}}, {"maximum offset", math.MaxInt64, 1, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := execute(h.ctx, request(tc.page, tc.size))
			if err != nil ||
				result.Items == nil ||
				result.Total != 4 ||
				result.Page != tc.page ||
				result.Size != tc.size ||
				!reflect.DeepEqual(ids(result), tc.want) {
				t.Fatal(result, err)
			}

			for _, item := range result.Items {
				expectedTime := storedTime
				if item.ID == "9007199254740997" {
					expectedTime = storedTime.Add(time.Hour)
				}
				if !item.CreatedAt.Equal(expectedTime) || item.Venue != "BINANCE" {
					t.Fatal("metadata changed", item)
				}
				if item.ID == "9007199254740996" && item.Status != "ARCHIVED" {
					t.Fatal("archive excluded/rewritten")
				}
			}
		})
	}
	// No incidental writes to either Aggregate; no idempotency/ID/job schema needed by the query.
	var accounts, books, versionSum, generationSum int64
	if err := h.pool.QueryRow(h.ctx, `SELECT count(*),sum(version),sum(deletion_generation) FROM trading_accounts`).Scan(
		&accounts,
		&versionSum,
		&generationSum,
	); err != nil {
		t.Fatal(err)
	}

	if err := h.pool.QueryRow(h.ctx, "SELECT count(*) FROM trading_books").Scan(&books); err != nil {
		t.Fatal(err)
	}

	if accounts != 8 || books != 2 || versionSum != 0 || generationSum != 2 {
		t.Fatal("query mutated fixture", accounts, books, versionSum, generationSum)
	}
}

func TestAccountListEmptyOwnerAndAuthority(t *testing.T) {
	h := setup(t)
	h.exec(t, "INSERT INTO members VALUES(77)")
	calls := 0
	execute, err := ownerread.NewAccountLister(h.pool, h.runner, func(_ context.Context, id string) error {
		calls++
		if id != "77" {
			t.Fatal(id)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	for range 2 {
		result, err := execute(h.ctx, query.ListAccountsQuery{OwnerID: "77", Size: 20})
		if err != nil || result.Items == nil || len(result.Items) != 0 || result.Total != 0 {
			t.Fatal(result, err)
		}
	}

	if calls != 2 {
		t.Fatal("authority not checked each time")
	}

	marker := errors.New("authority denied")
	deny := h.module(t, func(context.Context, string) error { return marker })
	result, err := deny(h.ctx, request(0, 20))
	if !errors.Is(err, marker) || !reflect.DeepEqual(result, query.AccountPage{}) {
		t.Fatal(result, err)
	}

	if _, err = ownerread.NewAccountLister(h.pool, h.runner, nil); !errors.Is(err, query.ErrUnavailable) {
		t.Fatal("default allow", err)
	}

	if _, err = ownerread.NewAccountLister(h.pool, nil, allowFixtureOwner); !errors.Is(err, query.ErrUnavailable) {
		t.Fatal(err)
	}

	if _, err = ownerread.NewAccountLister(nil, h.runner, allowFixtureOwner); !errors.Is(err, query.ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestAccountListRejectsScopeAndIsolationMismatch(t *testing.T) {
	h := setup(t)
	var saved *database.Scope
	read := func(reader *testsupport.Reader) error {
		_, err := reader.ListAccounts(h.ctx, ident.OwnerID(owner), 0, 20)
		return err
	}
	if err := read(testsupport.NewReader(h.pool, nil)); !errors.Is(err, database.ErrNoTx) {
		t.Fatal(err)
	}

	err := h.runner.Run(h.ctx, func(ctx context.Context, scope *database.Scope) error {
		saved = scope
		if err := read(testsupport.NewReader(h.other, scope)); !errors.Is(err, database.ErrForeignPool) {
			t.Fatal(err)
		}

		_, err := h.module(t, allowFixtureOwner)(ctx, request(0, 20))
		if !errors.Is(err, database.ErrNested) {
			t.Fatal(err)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := read(testsupport.NewReader(h.pool, saved)); !errors.Is(err, database.ErrClosed) {
		t.Fatal(err)
	}

	for _, isolation := range []pgx.TxIsoLevel{pgx.RepeatableRead, pgx.Serializable} {
		runner, _ := database.NewRunner(h.pool, database.Options{
			Isolation:      isolation,
			CleanupTimeout: time.Second,
			ObserveCleanup: func(error) {},
		})
		err := runner.Run(h.ctx, func(ctx context.Context, scope *database.Scope) error {
			_, err := testsupport.NewReader(h.pool, scope).ListAccounts(ctx, ident.OwnerID(owner), 0, 20)
			return err
		})
		if !errors.Is(err, query.ErrUnavailable) {
			t.Fatal("unsupported isolation accepted", err)
		}
	}

	for _, tc := range []struct {
		owner  ident.OwnerID
		offset int64
		size   int32
	}{
		{0, 0, 20},
		{ident.OwnerID(owner), -1, 20},
		{ident.OwnerID(owner), 0, 0},
		{ident.OwnerID(owner), 0, 101},
	} {
		_, err := testsupport.NewReader(h.pool, nil).ListAccounts(h.ctx, tc.owner, tc.offset, tc.size)
		if !errors.Is(err, query.ErrInvalidArgument) {
			t.Fatal(err)
		}
	}
}

func TestAccountListRejectsDamagedStoredProjection(t *testing.T) {
	for _, mode := range []string{"generation", "infinity", "zero id"} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)

			switch mode {
			case "generation":
				h.exec(t, "UPDATE trading_accounts SET deletion_generation=1 WHERE owner_member_id=$1", owner)
			case "infinity":
				h.exec(t, "UPDATE trading_accounts SET created_at='infinity' WHERE owner_member_id=$1", owner)
			case "zero id":
				h.add(t, 0, "ACTIVE", storedTime.Add(time.Hour))
			}

			result, err := h.module(t, allowFixtureOwner)(h.ctx, request(0, 20))
			if !errors.Is(err, query.ErrUnavailable) || !reflect.DeepEqual(result, query.AccountPage{}) {
				t.Fatal("damaged result returned", result, err)
			}

			if h.pool.Stat().AcquiredConns() != 0 {
				t.Fatal("rows/connection leaked")
			}
		})
	}
}

func TestAccountListCommitFailureSuppressesReadResult(t *testing.T) {
	h := setup(t)
	s := h.service(t, func(ctx context.Context, scope *database.Scope) error {
		_, err := scope.Exec(ctx, h.pool, "INSERT INTO deferred_checks VALUES('list-check','missing-parent')")
		return err
	})
	result, err := s(h.ctx, request(0, 20))
	if err == nil || !reflect.DeepEqual(result, query.AccountPage{}) {
		t.Fatal("commit failure became read success", result, err)
	}

	var count int
	if err := h.pool.QueryRow(h.ctx, "SELECT count(*) FROM deferred_checks").Scan(&count); err != nil ||
		count != 0 {
		t.Fatal("fixture write not rolled back", err)
	}

	if _, err := h.module(t, allowFixtureOwner)(h.ctx, request(0, 20)); err != nil {
		t.Fatal("pool unusable", err)
	}
}

func TestAccountListDoesNotLockWriters(t *testing.T) {
	h := setup(t)
	tx, err := h.other.Begin(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())

	if _, err = tx.Exec(h.ctx, "UPDATE trading_accounts SET display_name='uncommitted' WHERE owner_member_id=$1", owner); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(h.ctx, 2*time.Second)
	defer cancel()

	result, err := h.module(t, allowFixtureOwner)(ctx, request(0, 20))
	if err != nil || len(result.Items) != 1 || result.Items[0].DisplayName != "owner account" {
		t.Fatal("read waited for writer or saw uncommitted value", result, err)
	}
}

// The IDs run against the creation time, so pages cut by ID hold other Accounts.
func TestAccountListPagesFollowCreationTime(t *testing.T) {
	h := setup(t)
	h.add(t, 9007199254740995, "ACTIVE", storedTime.Add(2*time.Hour))
	h.add(t, 9007199254740996, "ACTIVE", storedTime.Add(time.Hour))
	execute := h.module(t, allowFixtureOwner)

	for page, want := range []string{"9007199254740995", "9007199254740996", "9223372036854775806"} {
		result, err := execute(h.ctx, request(int64(page), 1))
		if err != nil || result.Total != 3 || !reflect.DeepEqual(ids(result), []string{want}) {
			t.Fatal(page, result, err)
		}
	}
}

func TestAccountListReaderFailureReturnsNoSnapshot(t *testing.T) {
	h := setup(t)
	// The damaged row is the last one, after a row that could be read.
	h.add(t, 9007199254740995, "ACTIVE", storedTime)
	h.exec(t, "UPDATE trading_accounts SET created_at='-infinity' WHERE id=9007199254740995")

	err := h.runner.Run(h.ctx, func(ctx context.Context, scope *database.Scope) error {
		snapshot, err := testsupport.NewReader(h.pool, scope).ListAccounts(ctx, ident.OwnerID(owner), 0, 20)
		if !errors.Is(err, query.ErrUnavailable) || !reflect.ValueOf(snapshot).IsZero() {
			t.Error("damaged time returned a snapshot", snapshot, err)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	canceled, cancel := context.WithCancel(h.ctx)
	cancel()

	_, err = testsupport.NewReader(h.pool, nil).ListAccounts(canceled, ident.OwnerID(owner), 0, 20)
	for _, want := range []error{query.ErrUnavailable, context.Canceled, database.ErrNoTx} {
		if !errors.Is(err, want) {
			t.Fatal("the cause was lost", want, err)
		}
	}
}
