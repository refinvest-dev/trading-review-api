package accountbook

import (
	"context"
	_ "embed"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed testdata/book-creation-authority.sql
var bookCreationAuthoritySQL string

// InstallBookCreationAuthority installs the Book authority fixture in the caller's isolated schema.
func InstallBookCreationAuthority(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	var isolated bool
	err := pool.QueryRow(ctx, `SELECT current_database()='refinvest_integration' AND current_schema() ~ '^tr_tx_[0-9a-f]{24}$'`).Scan(&isolated)
	if err != nil || !isolated {
		t.Fatal("Book authority fixture requires an isolated integration schema", err)
	}

	if _, err := pool.Exec(ctx, bookCreationAuthoritySQL); err != nil {
		t.Fatal("Book authority fixture setup failed", err)
	}
}
