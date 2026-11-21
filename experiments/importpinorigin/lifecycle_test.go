package importpinorigin_test

import (
	"context"
	"errors"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func TestCompatibilityNullMarker_DoesNotEnforceNewWriterOrProveLegacy(t *testing.T) {
	h := setup(t)
	_, err := h.pool.Exec(h.ctx, `INSERT INTO ip_sessions(id,owner_id,book_id,policy_json,pin_json)
VALUES(901,7,10,'legacy-policy-opaque','legacy-pin-opaque')`)
	if err != nil {
		t.Fatal(err)
	}
	mustAdmit(t, h, baseRequest(), fixturePrepared(t, 902))
	expectCount(t, h, 1, `SELECT count(*) FROM ip_sessions WHERE id=901 AND native_origin_id IS NULL
AND policy_json='legacy-policy-opaque' AND pin_json='legacy-pin-opaque'`)
	// This direct new write is also allowed: nullable compatibility alone cannot identify legacy.
	_, err = h.pool.Exec(h.ctx, `INSERT INTO ip_sessions(id,owner_id,book_id,policy_json,pin_json)
VALUES(903,7,10,'unmarked-new','unmarked-new')`)
	if err != nil {
		t.Fatal(err)
	}
	expectCount(t, h, 2, "SELECT count(*) FROM ip_sessions WHERE native_origin_id IS NULL")
}

func TestStore_TxCapabilityRequired_NoPoolFallbackOrClosedReuse(t *testing.T) {
	h := setup(t)
	p := fixturePrepared(t, 904)
	missing := store{pool: h.pool}
	if err := missing.adopt(h.ctx, p.manifest); !errors.Is(err, database.ErrNoTx) {
		t.Fatalf("missing Tx fell back to the pool: %v", err)
	}
	var closed store
	if err := h.run(func(ctx context.Context, s store) error { closed = s; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := closed.adopt(h.ctx, p.manifest); !errors.Is(err, database.ErrClosed) {
		t.Fatalf("closed Tx was reused: %v", err)
	}
	expectCount(t, h, 0, "SELECT count(*) FROM ip_artifacts")
}

func TestCommittedIncompleteMapping_IsNotPermissionForAnotherAdmission(t *testing.T) {
	h := setup(t)
	req := baseRequest()
	_, err := h.pool.Exec(h.ctx, "INSERT INTO ip_requests(owner_id,request_key,fingerprint) VALUES($1,$2,$3)", req.owner, req.key, req.fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	p := fixturePrepared(t, 905)
	if result, err := h.admit(req, &p, nil); !errors.Is(err, errIntegrity) || result != (receipt{}) {
		t.Fatalf("incomplete mapping became a new admission: %v", err)
	}
	expectCount(t, h, 0, "SELECT count(*) FROM ip_sessions")
	expectCount(t, h, 1, "SELECT count(*) FROM ip_requests WHERE resource_id IS NULL")
}

func TestRollback_ReusedArtifacts_KeepOtherOwnerCommittedRows(t *testing.T) {
	h := setup(t)
	other := baseRequest()
	other.owner, other.book = 8, 20
	otherPrepared := fixturePrepared(t, 1001)
	original := mustAdmit(t, h, other, otherPrepared)
	p := fixturePrepared(t, 1002)
	injected := errors.New("synthetic new binding failure")
	result, err := h.admit(baseRequest(), &p, func(stage string) error {
		if stage == "origin" {
			return injected
		}
		return nil
	})
	if !errors.Is(err, injected) || result != (receipt{}) {
		t.Fatal("new attempt did not roll back")
	}
	expectCount(t, h, 3, "SELECT count(*) FROM ip_artifacts")
	expectCount(t, h, 1, "SELECT count(*) FROM ip_sessions WHERE owner_id=8")
	expectCount(t, h, 0, "SELECT count(*) FROM ip_sessions WHERE owner_id=7")
	replay, err := h.admit(other, nil, nil)
	if err != nil || replay != original {
		t.Fatalf("another owner's committed metadata changed: %v", err)
	}
}

func TestRawOnlyAndFixtureFullPurge_PreserveSharedMetadataAndBlockLateAdmission(t *testing.T) {
	h := setup(t)
	req := baseRequest()
	p := fixturePrepared(t, 1101)
	original := mustAdmit(t, h, req, p)
	other := req
	other.owner, other.book = 8, 20
	mustAdmit(t, h, other, fixturePrepared(t, 1102))

	if err := h.run(func(ctx context.Context, s store) error {
		if err := s.guard(ctx, req); err != nil {
			return err
		}
		_, err := s.scope.Exec(ctx, s.pool, "UPDATE ip_sessions SET raw_removed=true WHERE id=$1", p.id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	replay, err := h.admit(req, nil, nil)
	if err != nil || replay != original {
		t.Fatalf("raw-only changed original receipt: %v", err)
	}

	// This is a fixture scope block, not the production deletion workflow/control protocol.
	if err := h.run(func(ctx context.Context, s store) error {
		var key string
		if err := s.scope.Scan(ctx, s.pool, "SELECT request_key FROM ip_requests WHERE owner_id=$1 AND request_key=$2 FOR UPDATE",
			[]any{req.owner, req.key}, &key); err != nil {
			return err
		}
		if err := s.guard(ctx, req); err != nil {
			return err
		}
		if _, err := s.scope.Exec(ctx, s.pool, "UPDATE ip_books SET blocked=true WHERE id=$1 AND owner_id=$2", req.book, req.owner); err != nil {
			return err
		}
		if _, err := s.scope.Exec(ctx, s.pool, "DELETE FROM ip_requests WHERE owner_id=$1 AND request_key=$2", req.owner, req.key); err != nil {
			return err
		}
		if _, err := s.scope.Exec(ctx, s.pool, "DELETE FROM ip_origins WHERE session_id=$1", p.id); err != nil {
			return err
		}
		_, err := s.scope.Exec(ctx, s.pool, "DELETE FROM ip_sessions WHERE id=$1", p.id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	expectCount(t, h, 0, "SELECT count(*) FROM ip_sessions WHERE owner_id=7")
	expectCount(t, h, 1, "SELECT count(*) FROM ip_sessions WHERE owner_id=8")
	if result, err := h.admit(req, &p, nil); !errors.Is(err, errBlocked) || result != (receipt{}) {
		t.Fatalf("late admission after fixture block succeeded: %v", err)
	}
	if err := h.run(func(ctx context.Context, s store) error {
		removed, err := s.gc(ctx, p.terms.sha)
		if removed {
			return errors.New("GC deleted another owner's referenced metadata")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	expectCount(t, h, 3, "SELECT count(*) FROM ip_artifacts")
}
