// Package accountbook owns a non-production subset of existing Account/Book DDL in a disposable test schema.
package accountbook

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

func Open(t *testing.T) postgres.Database {
	t.Helper()
	db := postgres.Open(t)
	// This is fixture DDL only. The Member stub is not Go-owned production DDL or an authentication authority.
	_, err := db.Pool.Exec(context.Background(), `CREATE TABLE members(id bigint PRIMARY KEY);
CREATE TABLE trading_accounts(
id bigint PRIMARY KEY,owner_member_id bigint NOT NULL REFERENCES members(id),venue varchar(20) NOT NULL CHECK(venue='BINANCE'),
display_name varchar(100) NOT NULL CHECK(length(display_name)>0),status varchar(30) NOT NULL CHECK(status IN('ACTIVE','ARCHIVED','DELETION_PENDING','DELETION_FAILED')),
deletion_generation bigint NOT NULL DEFAULT 0 CHECK(deletion_generation>=0),created_at timestamptz NOT NULL,updated_at timestamptz NOT NULL,version bigint NOT NULL DEFAULT 0,UNIQUE(id,owner_member_id));
CREATE TABLE trading_books(
id bigint PRIMARY KEY,account_id bigint NOT NULL,owner_member_id bigint NOT NULL,venue varchar(20) NOT NULL CHECK(venue='BINANCE'),
display_name varchar(100) NOT NULL CHECK(length(display_name)>0),product_family varchar(30) NOT NULL CHECK(product_family='LINEAR_PERPETUAL'),
position_mode varchar(20) NOT NULL CHECK(position_mode='ONE_WAY'),settlement_asset varchar(10) NOT NULL CHECK(settlement_asset='USDT'),review_timezone varchar(100) NOT NULL,
status varchar(30) NOT NULL CHECK(status IN('ACTIVE','ARCHIVED','DELETION_PENDING','DELETION_FAILED')),deletion_generation bigint NOT NULL DEFAULT 0 CHECK(deletion_generation>=0),
created_at timestamptz NOT NULL,updated_at timestamptz NOT NULL,version bigint NOT NULL DEFAULT 0,latest_ledger_revision_id uuid,
CONSTRAINT trading_books_account_owner_fk FOREIGN KEY(account_id,owner_member_id) REFERENCES trading_accounts(id,owner_member_id),UNIQUE(id,owner_member_id));
CREATE TABLE trading_deleted_resources(owner_member_id bigint NOT NULL REFERENCES members(id),target_type varchar(30) NOT NULL,target_id bigint NOT NULL,
deletion_request_id bigint NOT NULL,PRIMARY KEY(owner_member_id,target_type,target_id));
INSERT INTO members VALUES(9007199254740993),(9007199254740994);
INSERT INTO trading_accounts(id,owner_member_id,venue,display_name,status,created_at,updated_at) VALUES
(9223372036854775806,9007199254740993,'BINANCE','owner account','ACTIVE',now(),now()),
(202,9007199254740994,'BINANCE','foreign account','ACTIVE',now(),now());
INSERT INTO trading_books(id,account_id,owner_member_id,venue,display_name,product_family,position_mode,settlement_asset,review_timezone,status,created_at,updated_at) VALUES
(9223372036854775807,9223372036854775806,9007199254740993,'BINANCE','owner book','LINEAR_PERPETUAL','ONE_WAY','USDT','UTC','ACTIVE',now(),now()),
(302,202,9007199254740994,'BINANCE','foreign book','LINEAR_PERPETUAL','ONE_WAY','USDT','UTC','ACTIVE',now(),now());`)
	if err != nil {
		t.Fatal("Account/Book fixture setup failed")
	}

	return db
}

func InstallAccountControls(t *testing.T, ctx context.Context, pool *pgxpool.Pool, migration string) {
	t.Helper()

	ddl, err := os.ReadFile(migration)
	if err != nil {
		t.Fatal("Account control migration:", err)
	}
	if _, err := pool.Exec(ctx, string(ddl)); err != nil {
		t.Fatal("Account control fixture:", err)
	}
}
