package identity_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

const ddl = `CREATE TABLE trading_review_snowflake_nodes(
node_id smallint PRIMARY KEY CHECK(node_id BETWEEN 0 AND 1023),
last_millisecond bigint NOT NULL CHECK(last_millisecond BETWEEN -1 AND 2199023255551),
sequence integer NOT NULL CHECK(sequence BETWEEN 0 AND 4095),
CHECK(last_millisecond>=0 OR sequence=0))`

func runner(t *testing.T, pool *pgxpool.Pool) *database.Runner {
	t.Helper()
	r, err := database.NewRunner(pool, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) {}})
	if err != nil {
		t.Fatal(err)
	}

	return r
}

func generator(t *testing.T, pool *pgxpool.Pool, node int64, timeout time.Duration) *identity.Snowflake {
	t.Helper()
	g, err := identity.NewSnowflake(pool, runner(t, pool), node, timeout)
	if err != nil {
		t.Fatal(err)
	}

	return g
}

func setup(t *testing.T) postgres.Database {
	t.Helper()
	db := postgres.Open(t)
	if _, err := db.Pool.Exec(context.Background(), ddl); err != nil {
		t.Fatal("owned state fixture setup failed")
	}

	return db
}

func TestPostgresSnowflakePersistsAcrossInstancesAndReturnsCommittedIDs(t *testing.T) {
	db := setup(t)
	prepareState(t, db, 17, -1, 0)
	g := generator(t, db.Pool, 17, 3*time.Second)
	first, err := g.Next(context.Background())
	if err != nil || first <= 0 {
		t.Fatal("first allocation failed", err)
	}

	var committed int64
	if err := db.Other.QueryRow(context.Background(), `SELECT (last_millisecond<<22)|(node_id::bigint<<12)|sequence::bigint FROM trading_review_snowflake_nodes WHERE node_id=17`).Scan(&committed); err != nil ||
		committed != first {
		t.Fatal("ID returned before state became visible to another connection")
	}
	// A fresh allocator with a distinct pool has no shared process-local ID state.
	restarted := generator(t, db.Other, 17, 3*time.Second)
	second, err := restarted.Next(context.Background())
	if err != nil || second <= first {
		t.Fatal("restart reused a durable ID", err)
	}

	prepareState(t, db, 18, -1, 0)
	other, err := generator(t, db.Pool, 18, 3*time.Second).Next(context.Background())
	if err != nil || other == first || other == second {
		t.Fatal("node bits collided")
	}
}

func TestPostgresSnowflakeSameNodeConcurrencyIsCoordinated(t *testing.T) {
	db := setup(t)
	prepareState(t, db, 19, -1, 0)
	generators := []*identity.Snowflake{
		generator(t, db.Pool, 19, 3*time.Second),
		generator(t, db.Other, 19, 3*time.Second),
	}
	type result struct {
		id  int64
		err error
	}
	results := make(chan result, 64)
	var done sync.WaitGroup

	for index := 0; index < 32; index++ {
		done.Add(1)
		go func(index int) {
			defer done.Done()

			for n := 0; n < 2; n++ {
				id, err := generators[index%2].Next(context.Background())
				results <- result{id, err}
			}
		}(index)
	}

	done.Wait()
	close(results)
	seen := map[int64]bool{}

	for result := range results {
		if result.err != nil || result.id <= 0 || seen[result.id] {
			t.Fatal("duplicate/failed concurrent allocation", result.err)
		}

		seen[result.id] = true
	}

	if len(seen) != 64 {
		t.Fatal("missing concurrent IDs")
	}
}

func TestPostgresSnowflakeRejectsClockRollbackAndMissingStateWithoutFallback(t *testing.T) {
	db := setup(t)
	g := generator(t, db.Pool, 21, time.Second)
	if _, err := db.Pool.Exec(context.Background(), `INSERT INTO trading_review_snowflake_nodes VALUES(21,floor(extract(epoch FROM clock_timestamp())*1000)::bigint-1704067200000+60000,0)`); err != nil {
		t.Fatal("clock fixture failed")
	}

	if id, err := g.Next(context.Background()); id != 0 || !errors.Is(err, identity.ErrClock) {
		t.Fatal("clock rollback returned an ID", err)
	}

	missing := postgres.Open(t)
	if id, err := generator(t, missing.Pool, 21, time.Second).Next(context.Background()); id != 0 ||
		!errors.Is(err, identity.ErrUnavailable) ||
		strings.Contains(err.Error(), "trading_review") {
		t.Fatal("missing schema triggered fallback or leaked details")
	}

	var absent bool
	if err := missing.Pool.QueryRow(context.Background(), `SELECT to_regclass('trading_review_snowflake_nodes') IS NULL`).Scan(&absent); err != nil ||
		!absent {
		t.Fatal("allocator created a table automatically")
	}
}

func TestPostgresSnowflakeRejectsNestedTxAndBoundsLockWait(t *testing.T) {
	db := setup(t)
	prepareState(t, db, 23, -1, 0)
	r := runner(t, db.Pool)
	g, err := identity.NewSnowflake(db.Pool, r, 23, time.Second)
	if err != nil {
		t.Fatal(err)
	}

	err = r.Run(context.Background(), func(ctx context.Context, _ *database.Scope) error {
		id, err := g.Next(ctx)
		if id != 0 {
			t.Fatal("nested allocation exposed ID")
		}

		return err
	})
	if !errors.Is(err, database.ErrNested) {
		t.Fatal("allocator joined a business transaction", err)
	}

	if _, err = g.Next(context.Background()); err != nil {
		t.Fatal(err)
	}

	holder, err := db.Pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(context.Background())

	if _, err = holder.Exec(context.Background(), `SELECT node_id FROM trading_review_snowflake_nodes WHERE node_id=23 FOR UPDATE`); err != nil {
		t.Fatal("lock fixture failed")
	}

	cleanupObserved := false
	otherRunner, err := database.NewRunner(db.Other, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) { cleanupObserved = true }})
	if err != nil {
		t.Fatal(err)
	}

	blocked, err := identity.NewSnowflake(db.Other, otherRunner, 23, time.Second)
	if err != nil {
		t.Fatal(err)
	}

	timedctx, cancel := context.WithTimeout(context.Background(), 75*time.Millisecond)
	defer cancel()

	id, allocationErr := blocked.Next(timedctx)
	if id != 0 ||
		!errors.Is(timedctx.Err(), context.DeadlineExceeded) ||
		(!errors.Is(allocationErr, context.DeadlineExceeded) &&
			!errors.Is(allocationErr, identity.ErrUncertain)) {
		t.Fatal("row lock wait ignored deadline or returned ID", allocationErr)
	}
	if errors.Is(allocationErr, identity.ErrUncertain) != cleanupObserved {
		t.Fatal("cleanup uncertainty was hidden or unobserved")
	}

	if err = holder.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}

	if id, err := blocked.Next(context.Background()); id <= 0 || err != nil {
		t.Fatal("allocation did not recover after lock release", err)
	}
}

func TestPostgresSnowflakeCanceledCallAndForeignRunnerReturnNoID(t *testing.T) {
	db := setup(t)
	g := generator(t, db.Pool, 25, time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if id, err := g.Next(ctx); id != 0 || !errors.Is(err, context.Canceled) {
		t.Fatal("canceled allocation returned an ID", err)
	}

	foreign, err := identity.NewSnowflake(db.Pool, runner(t, db.Other), 25, time.Second)
	if err != nil {
		t.Fatal(err)
	}

	if id, err := foreign.Next(context.Background()); id != 0 || !errors.Is(err, identity.ErrUnavailable) {
		t.Fatal("foreign pool runner was accepted")
	}
}

// prepareState is a test fixture action. Production construction and Next do not
// create this row; a test must declare which state its scenario starts from.
func prepareState(t *testing.T, db postgres.Database, node, millis, sequence int64) {
	t.Helper()
	if _, err := db.Pool.Exec(context.Background(), `INSERT INTO trading_review_snowflake_nodes VALUES($1,$2,$3)`, node, millis, sequence); err != nil {
		t.Fatal("owned state fixture provisioning failed")
	}
}

func TestPostgresSnowflakeCommitFailureDoesNotExposeUncommittedID(t *testing.T) {
	db := setup(t)
	prepareState(t, db, 27, -1, 0)
	// The sequence is a test-only, nontransactional observation of a deferred
	// UPDATE trigger. It proves we reached commit, even though the row rolls back.
	_, err := db.Pool.Exec(context.Background(), `CREATE SEQUENCE allocation_commit_observed;
CREATE FUNCTION reject_allocation_commit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM nextval('allocation_commit_observed');
    RAISE EXCEPTION 'fixture deferred update failure' USING ERRCODE='23514';
END $$;
CREATE CONSTRAINT TRIGGER allocation_commit_gate AFTER UPDATE ON trading_review_snowflake_nodes
DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_allocation_commit();`)
	if err != nil {
		t.Fatal("deferred update fixture failed")
	}

	g := generator(t, db.Pool, 27, time.Second)
	if id, err := g.Next(context.Background()); id != 0 || !errors.Is(err, identity.ErrUnavailable) {
		t.Fatal("failed commit exposed an ID", err)
	}
	var called bool
	if err := db.Other.QueryRow(context.Background(), `SELECT is_called FROM allocation_commit_observed`).Scan(&called); err != nil || !called {
		t.Fatal("test never reached deferred UPDATE/commit", err)
	}
	var millis, sequence int64
	if err := db.Other.QueryRow(context.Background(), `SELECT last_millisecond,sequence FROM trading_review_snowflake_nodes WHERE node_id=27`).Scan(&millis, &sequence); err != nil || millis != -1 || sequence != 0 {
		t.Fatal("failed UPDATE/commit changed prepared state", err)
	}
	if _, err := db.Pool.Exec(context.Background(), `DROP TRIGGER allocation_commit_gate ON trading_review_snowflake_nodes`); err != nil {
		t.Fatal("commit gate removal failed")
	}
	if id, err := g.Next(context.Background()); id <= 0 || err != nil {
		t.Fatal("allocator did not recover after known rollback", err)
	}
}

func TestPostgresSnowflakeMissingAndDeletedStateRemainMissing(t *testing.T) {
	db := setup(t)
	g := generator(t, db.Pool, 31, time.Second)
	assertMissing := func(g *identity.Snowflake) {
		t.Helper()
		if id, err := g.Next(context.Background()); id != 0 || err != identity.ErrState {
			t.Fatal("missing state initialized or misclassified", err)
		}
		var count int
		if err := db.Other.QueryRow(context.Background(), `SELECT count(*) FROM trading_review_snowflake_nodes`).Scan(&count); err != nil || count != 0 {
			t.Fatal("allocator recreated state", err)
		}
	}
	assertMissing(g)
	prepareState(t, db, 31, -1, 0)
	if id, err := g.Next(context.Background()); id <= 0 || err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(context.Background(), `DELETE FROM trading_review_snowflake_nodes WHERE node_id=31`); err != nil {
		t.Fatal(err)
	}
	assertMissing(g)
	assertMissing(generator(t, db.Other, 31, time.Second))
}

func TestPostgresSnowflakeAdvancesSeedWithoutAttemptingInsert(t *testing.T) {
	db := setup(t)
	var millis int64
	if err := db.Pool.QueryRow(context.Background(), `SELECT floor(extract(epoch FROM clock_timestamp())*1000)::bigint-1704067200000-60000`).Scan(&millis); err != nil {
		t.Fatal(err)
	}
	prepareState(t, db, 33, millis, 4095)
	if _, err := db.Pool.Exec(context.Background(), `CREATE FUNCTION reject_allocator_insert() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'fixture forbids insert' USING ERRCODE='42501'; END $$;
CREATE TRIGGER no_allocator_insert BEFORE INSERT ON trading_review_snowflake_nodes
FOR EACH ROW EXECUTE FUNCTION reject_allocator_insert();`); err != nil {
		t.Fatal(err)
	}
	// Prove the fixture actually forbids INSERT, including ON CONFLICT paths.
	if _, err := db.Pool.Exec(context.Background(), `INSERT INTO trading_review_snowflake_nodes VALUES(33,-1,0) ON CONFLICT(node_id) DO NOTHING`); err == nil {
		t.Fatal("insert gate did not reject")
	}
	g := generator(t, db.Pool, 33, time.Second)
	id, err := g.Next(context.Background())
	seedID := millis<<22 | 33<<12 | 4095
	if err != nil || id <= seedID {
		t.Fatal("normal allocation attempted INSERT or regressed seed", err)
	}
	var committed int64
	if err := db.Other.QueryRow(context.Background(), `SELECT (last_millisecond<<22)|(node_id::bigint<<12)|sequence::bigint FROM trading_review_snowflake_nodes WHERE node_id=33`).Scan(&committed); err != nil || committed != id {
		t.Fatal("seed advancement not committed", err)
	}
}

func TestPostgresSnowflakeSkippedUpdateReturnsNoID(t *testing.T) {
	db := setup(t)
	prepareState(t, db, 34, -1, 0)
	if _, err := db.Pool.Exec(context.Background(), `CREATE FUNCTION skip_allocator_update() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NULL; END $$;
CREATE TRIGGER skip_update BEFORE UPDATE ON trading_review_snowflake_nodes FOR EACH ROW EXECUTE FUNCTION skip_allocator_update();`); err != nil {
		t.Fatal(err)
	}
	if id, err := generator(t, db.Pool, 34, time.Second).Next(context.Background()); id != 0 || err != identity.ErrState {
		t.Fatal("zero-row update returned ID", err)
	}
	var millis int64
	if err := db.Other.QueryRow(context.Background(), `SELECT last_millisecond FROM trading_review_snowflake_nodes WHERE node_id=34`).Scan(&millis); err != nil || millis != -1 {
		t.Fatal("skipped update altered state", err)
	}
}
