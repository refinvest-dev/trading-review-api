package importpinorigin_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

var errNoCommittedReceipt = errors.New("fixture found no original receipt after namespace fence")

// resolveOriginal never admits a new Session, prepares a candidate or allocates an
// ID. A provisional key is rolled back on fenced absence. This tests the retained
// namespace fixture, not production retention/expiry/tombstone or a recovery API.
func resolveOriginal(ctx context.Context, s store, req request) (receipt, error) {
	inserted, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO ip_requests(owner_id, request_key, fingerprint)
VALUES ($1, $2, $3)
ON CONFLICT (owner_id, request_key) DO NOTHING`, req.owner, req.key, req.fingerprint)
	if err != nil {
		return receipt{}, err
	}
	var fingerprint string
	var resource pgtype.Int8
	if err := s.scope.Scan(ctx, s.pool, `
SELECT fingerprint, resource_id
FROM ip_requests
WHERE owner_id = $1 AND request_key = $2
FOR UPDATE`, []any{req.owner, req.key}, &fingerprint, &resource); err != nil {
		return receipt{}, err
	}
	if err := s.guard(ctx, req); err != nil {
		return receipt{}, err
	}
	if inserted == 1 {
		return receipt{}, errNoCommittedReceipt
	}
	if fingerprint != req.fingerprint {
		return receipt{}, errConflict
	}
	if !resource.Valid {
		return receipt{}, errIntegrity
	}
	return s.load(ctx, req, resource.Int64)
}

func (h *harness) resolve(ctx context.Context, req request) (receipt, error) {
	work := *h
	work.ctx = ctx
	return work.receiptTx(func(ctx context.Context, s store) (receipt, error) {
		return resolveOriginal(ctx, s, req)
	})
}

func expectNativeRows(t *testing.T, h *harness, want int64) {
	t.Helper()
	for _, table := range []string{"ip_sessions", "ip_origins", "ip_requests"} {
		expectCount(t, h, want, "SELECT count(*) FROM "+table)
	}
	artifacts := int64(0)
	if want != 0 {
		artifacts = 3
	}
	expectCount(t, h, artifacts, "SELECT count(*) FROM ip_artifacts")
}

func requireOriginal(t *testing.T, result receipt, p prepared) {
	t.Helper()
	if result.id != p.id || result.pin != p.pin || result.policy != p.policy ||
		result.rule != p.rule || result.profile != p.profile || result.manifest != p.manifest.sha ||
		result.evidence != p.evidence.sha || result.termsID != p.termsID || result.termsSHA != p.terms.sha {
		t.Fatal("recovery changed original Session/pin/origin binding")
	}
}

func TestRecoveryOnly_FencedMissAndIncompleteMapping_DoNotAdmit(t *testing.T) {
	for _, incomplete := range []bool{false, true} {
		name := "absent"
		if incomplete {
			name = "committed-incomplete"
		}
		t.Run(name, func(t *testing.T) {
			h := setup(t)
			req := baseRequest()
			want := errNoCommittedReceipt
			if incomplete {
				_, err := h.pool.Exec(h.ctx, `
INSERT INTO ip_requests(owner_id, request_key, fingerprint)
VALUES ($1, $2, $3)`, req.owner, req.key, req.fingerprint)
				if err != nil {
					t.Fatal(err)
				}
				want = errIntegrity
			}

			result, err := h.resolve(h.ctx, req)
			if !errors.Is(err, want) || result != (receipt{}) {
				t.Fatalf("absence/incomplete mapping became a new admission: %v", err)
			}
			expectCount(t, h, 0, "SELECT count(*) FROM ip_sessions")
			expectCount(t, h, 0, "SELECT count(*) FROM ip_origins")
			expectCount(t, h, 0, "SELECT count(*) FROM ip_artifacts")
			if incomplete {
				expectCount(t, h, 1, "SELECT count(*) FROM ip_requests WHERE resource_id IS NULL")
			} else {
				expectCount(t, h, 0, "SELECT count(*) FROM ip_requests")
			}
		})
	}
}
