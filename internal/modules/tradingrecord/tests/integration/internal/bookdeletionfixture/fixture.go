// Package bookdeletionfixture provides disposable schema and related-run participants for Book deletion tests.
package bookdeletionfixture

import (
	"context"
	_ "embed"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

//go:embed testdata/requests.sql
var requests string

//go:embed testdata/authority-fixture.sql
var authority string

//go:embed testdata/member-authority-book-delete-candidate.sql
var authorityCandidate string

//go:embed testdata/worksets.sql
var worksets string

func InstallRequests(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	install(t, ctx, pool, requests)
}

// InstallAuthority expects the harness to have installed and seeded auth_member_access.
func InstallAuthority(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	install(t, ctx, pool, authority)
	install(t, ctx, pool, authorityCandidate)
}

// InstallWorksets expects the harness to have installed the request and ImportSession tables.
func InstallWorksets(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	install(t, ctx, pool, worksets)
}

func install(t *testing.T, ctx context.Context, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(ctx, sql); err != nil {
		t.Fatal("Book deletion fixture:", err)
	}
}

func CaptureRelated(pool *pgxpool.Pool, scope *database.Scope, kind string) deletion.CaptureBookInventory {
	return func(ctx context.Context, cmd bookdelete.Command, target bookdelete.Target) (deletion.BookInventory, error) {
		var ids []int64
		err := scope.Scan(ctx, pool, `
SELECT ARRAY(SELECT id FROM fixture_related_runs
             WHERE owner_id=$1::text::bigint AND book_id=$2 AND kind=$3 ORDER BY id)`,
			[]any{cmd.OwnerID, target.BookID, kind}, &ids)
		if err != nil {
			return deletion.BookInventory{}, err
		}

		return deletion.BookInventory{
			Count: int64(len(ids)),
			Persist: func(ctx context.Context, receipt bookdelete.Receipt) error {
				_, err := scope.Exec(ctx, pool, `
INSERT INTO fixture_cleanup_intents (request_id,kind,run_id,generation)
SELECT $1,$2,id,$4 FROM unnest($3::bigint[]) AS run(id)`, receipt.ID, kind, ids, receipt.Generation)
				return err
			},
		}, nil
	}
}
