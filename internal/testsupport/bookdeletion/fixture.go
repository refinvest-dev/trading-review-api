// Package bookdeletion provides disposable schema and related-run participants for Book deletion tests.
package bookdeletion

import (
	"context"
	_ "embed"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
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
func InstallWorksets(t *testing.T, ctx context.Context, pool *pgxpool.Pool, parentMigration string) {
	t.Helper()
	install(t, ctx, pool, worksets)
	installWorksetMigrations(t, ctx, pool, parentMigration)
}

// InstallWorksetsOverRuns is InstallWorksets for a harness that already holds the Run, attempt and dispatch tables.
func InstallWorksetsOverRuns(t *testing.T, ctx context.Context, pool *pgxpool.Pool, parentMigration string) {
	t.Helper()
	before, standIns, found := strings.Cut(worksets, "CREATE TABLE trading_normalization_runs")
	_, after, ends := strings.Cut(standIns, "CREATE TABLE trading_deletion_worksets")
	if !found || !ends {
		t.Fatal("Book deletion fixture no longer declares the Run stand-ins before the worksets")
	}
	install(t, ctx, pool, before+"CREATE TABLE trading_deletion_worksets"+after)
	installWorksetMigrations(t, ctx, pool, parentMigration)
}

func installWorksetMigrations(t *testing.T, ctx context.Context, pool *pgxpool.Pool, parentMigration string) {
	t.Helper()

	ddl, err := os.ReadFile(parentMigration)
	if err != nil {
		t.Fatal("Book deletion parent migration:", err)
	}
	install(t, ctx, pool, string(ddl))

	// The later Record migrations that the deletion steps need.
	for _, name := range []string{"0010_import_session_deletion.sql", "0012_latest_analysis_run.sql"} {
		migration, err := os.ReadFile(filepath.Join(filepath.Dir(parentMigration), name))
		if err != nil {
			t.Fatal("Record deletion migration:", err)
		}
		install(t, ctx, pool, string(migration))
	}
}

func install(t *testing.T, ctx context.Context, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(ctx, sql); err != nil {
		t.Fatal("Book deletion fixture:", err)
	}
}

func CaptureRelated(pool *pgxpool.Pool, scope *database.Scope, kind string) bookdelete.CaptureBookInventory {
	return func(ctx context.Context, cmd bookdelete.Command, target bookdelete.Target) (bookdelete.BookInventory, error) {
		var ids []int64
		err := scope.Scan(ctx, pool, `
SELECT ARRAY(SELECT id FROM fixture_related_runs
             WHERE owner_id=$1::text::bigint AND book_id=$2 AND kind=$3 ORDER BY id)`,
			[]any{cmd.OwnerID, target.BookID, kind}, &ids)
		if err != nil {
			return bookdelete.BookInventory{}, err
		}

		return bookdelete.BookInventory{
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
