package importpinorigin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func baseRequest() request {
	return request{owner: 7, book: 10, key: "synthetic-request", fingerprint: "synthetic-input-a"}
}

func mustAdmit(t *testing.T, h *harness, req request, p prepared) receipt {
	t.Helper()
	result, err := h.admit(req, &p, nil)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestAdmission_RawOriginAndMapping_CommitInOneTransaction(t *testing.T) {
	h := setup(t)
	p := fixturePrepared(t, 101)
	result := mustAdmit(t, h, baseRequest(), p)
	if result.id != p.id || result.pin != p.pin || result.policy != p.policy ||
		result.manifest != p.manifest.sha || result.evidence != p.evidence.sha || result.termsSHA != p.terms.sha {
		t.Fatal("receipt differs from original binding")
	}
	for _, a := range []artifact{p.manifest, p.evidence, p.terms} {
		var raw []byte
		var size int64
		if err := h.other.QueryRow(h.ctx, "SELECT content_bytes,byte_count FROM ip_artifacts WHERE content_sha256=$1", a.sha).Scan(&raw, &size); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(raw, a.raw) || size != int64(len(a.raw)) {
			t.Fatal("artifact bytes/size were normalized or changed")
		}
	}
	expectCount(t, h, 1, `SELECT count(*) FROM ip_sessions s JOIN ip_origins o ON o.session_id=s.id
JOIN ip_requests r ON r.resource_id=s.id WHERE s.txid=o.txid AND s.txid=r.txid
AND NOT EXISTS(SELECT 1 FROM ip_artifacts a WHERE a.txid<>s.txid)`)
	var isolation string
	if err := h.run(func(ctx context.Context, s store) error {
		return s.scope.Scan(ctx, s.pool, "SHOW transaction_isolation", nil, &isolation)
	}); err != nil || isolation != "read committed" {
		t.Fatalf("unexpected isolation: %q %v", isolation, err)
	}
}

func TestNativeOrigin_DeferredOwnerAndSelfReferences_RejectIncompleteState(t *testing.T) {
	for _, test := range []struct {
		name, sql, state string
	}{
		{"missing-origin-at-commit", `INSERT INTO ip_sessions(id,owner_id,book_id,native_origin_id,policy_json,pin_json)
VALUES(1,7,10,1,'{}','{}')`, "23503"},
		{"wrong-self-id", `INSERT INTO ip_sessions(id,owner_id,book_id,native_origin_id,policy_json,pin_json)
VALUES(1,7,10,2,'{}','{}')`, "23514"},
		{"wrong-parent-owner", `INSERT INTO ip_sessions(id,owner_id,book_id,native_origin_id,policy_json,pin_json)
VALUES(1,8,10,1,'{}','{}')`, "23503"},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := setup(t)
			callbackReturned := false
			err := h.run(func(ctx context.Context, s store) error {
				_, err := s.scope.Exec(ctx, s.pool, test.sql)
				callbackReturned = err == nil
				return err
			})
			expectState(t, err, test.state)
			if test.name == "missing-origin-at-commit" && !callbackReturned {
				t.Fatal("expected deferred failure after successful callback")
			}
			expectCount(t, h, 0, "SELECT count(*) FROM ip_sessions")
		})
	}

	t.Run("origin-owner-and-uniqueness", func(t *testing.T) {
		h := setup(t)
		p := fixturePrepared(t, 201)
		mustAdmit(t, h, baseRequest(), p)
		for _, test := range []struct{ name, sql, state string }{
			{"owner-mismatch", `INSERT INTO ip_sessions(id,owner_id,book_id,native_origin_id,policy_json,pin_json)
VALUES(202,7,10,202,'{}','{}'); INSERT INTO ip_origins
SELECT 202,8,hash_rule,manifest_sha256,profile_id,evidence_sha256,terms_id,terms_sha256,txid_current()
FROM ip_origins WHERE session_id=201`, "23503"},
			{"duplicate", `INSERT INTO ip_origins SELECT * FROM ip_origins WHERE session_id=201`, "23505"},
		} {
			t.Run(test.name, func(t *testing.T) {
				err := h.run(func(ctx context.Context, s store) error {
					_, err := s.scope.Exec(ctx, s.pool, test.sql)
					return err
				})
				expectState(t, err, test.state)
				expectCount(t, h, 1, "SELECT count(*) FROM ip_sessions")
				expectCount(t, h, 1, "SELECT count(*) FROM ip_origins")
			})
		}
	})
}

func TestRollback_EachAdmissionCheckpoint_ReturnsNoResultOrPartialRows(t *testing.T) {
	for _, stage := range []string{"namespace", "artifacts", "session", "origin", "complete", "before-commit"} {
		t.Run(stage, func(t *testing.T) {
			h := setup(t)
			p := fixturePrepared(t, 301)
			injected := errors.New("synthetic callback failure")
			result, err := h.admit(baseRequest(), &p, func(current string) error {
				if current == stage {
					return injected
				}
				return nil
			})
			if !errors.Is(err, injected) || result != (receipt{}) {
				t.Fatalf("failure was not propagated with zero result: %v", err)
			}
			for _, table := range []string{"ip_sessions", "ip_origins", "ip_artifacts", "ip_requests"} {
				expectCount(t, h, 0, "SELECT count(*) FROM "+table)
			}
		})
	}

	t.Run("deferred-commit-failure-after-complete", func(t *testing.T) {
		h := setup(t)
		p := fixturePrepared(t, 302)
		stagedSuccessfully := false
		result, err := h.receiptTx(func(ctx context.Context, s store) (receipt, error) {
			staged, err := s.admit(ctx, baseRequest(), &p, nil)
			if err != nil {
				return receipt{}, err
			}
			stagedSuccessfully = staged.id == p.id
			// A successful callback can still fail the deferred reverse FK at commit.
			_, err = s.scope.Exec(ctx, s.pool, "DELETE FROM ip_origins WHERE session_id=$1", p.id)
			return staged, err
		})
		expectState(t, err, "23503")
		if !stagedSuccessfully || result != (receipt{}) {
			t.Fatal("commit failure exposed a staged receipt")
		}
		for _, table := range []string{"ip_sessions", "ip_origins", "ip_artifacts", "ip_requests"} {
			expectCount(t, h, 0, "SELECT count(*) FROM "+table)
		}
	})
}

func TestBinding_PreparedAndStoredReferences_AreNotGuaranteedByGenericFK(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*prepared)
	}{
		{"profile", func(p *prepared) { p.profile = "wrong-profile" }},
		{"policy", func(p *prepared) { p.policy = strings.ReplaceAll(p.policy, "TRADING_RETENTION_V1", "OTHER_V1") }},
		{"raw-pin", func(p *prepared) { p.pin += " " }},
		{"terms-id", func(p *prepared) { p.termsID = "other-terms" }},
		{"wrong-role", func(p *prepared) { p.manifest, p.terms = p.terms, p.manifest }},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := setup(t)
			p := fixturePrepared(t, 401)
			test.mutate(&p)
			result, err := h.admit(baseRequest(), &p, nil)
			if err == nil || result != (receipt{}) {
				t.Fatal("mismatched preparation was accepted")
			}
			expectCount(t, h, 0, "SELECT count(*) FROM ip_requests")
			expectCount(t, h, 0, "SELECT count(*) FROM ip_artifacts")
		})
	}

	t.Run("FK-is-not-schema-approval", func(t *testing.T) {
		h := setup(t)
		p := fixturePrepared(t, 402)
		err := h.run(func(ctx context.Context, s store) error {
			for _, a := range []artifact{p.manifest, p.evidence, p.terms} {
				if err := s.adopt(ctx, a); err != nil {
					return err
				}
			}
			_, err := s.scope.Exec(ctx, s.pool, `INSERT INTO ip_sessions(id,owner_id,book_id,native_origin_id,policy_json,pin_json)
VALUES($1,7,10,$1,$2,$3)`, p.id, p.policy, p.pin)
			if err != nil {
				return err
			}
			_, err = s.scope.Exec(ctx, s.pool, `INSERT INTO ip_origins
VALUES($1,7,$2,$3,'wrong-profile',$4,$5,$6,txid_current())`, p.id, p.rule, p.manifest.sha, p.evidence.sha, p.termsID, p.terms.sha)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		err = h.run(func(ctx context.Context, s store) error {
			_, err := s.load(ctx, baseRequest(), p.id)
			return err
		})
		if !errors.Is(err, errBinding) {
			t.Fatalf("stored schema/profile mismatch escaped metadata validation: %v", err)
		}
	})
}

func TestArchive_ByteLimitsChecksumAndImmutableRows(t *testing.T) {
	h := setup(t)
	for _, test := range []struct {
		name, sql, state string
		args             []any
	}{
		{"wrong-count", `INSERT INTO ip_artifacts(content_sha256,content_bytes,byte_count) VALUES($1,$2,2)`, "23514", []any{sha([]byte("x")), []byte("x")}},
		{"wrong-digest", `INSERT INTO ip_artifacts(content_sha256,content_bytes,byte_count) VALUES($1,$2,1)`, "23514", []any{strings.Repeat("0", 64), []byte("x")}},
		{"over-size", `INSERT INTO ip_artifacts(content_sha256,content_bytes,byte_count) VALUES($1,$2,$3)`, "23514", []any{sha(bytes.Repeat([]byte("x"), 262145)), bytes.Repeat([]byte("x"), 262145), 262145}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := h.pool.Exec(h.ctx, test.sql, test.args...)
			expectState(t, err, test.state)
		})
	}

	boundary := artifact{raw: bytes.Repeat([]byte("x"), 262144)}
	boundary.sha = sha(boundary.raw)
	if err := h.run(func(ctx context.Context, s store) error { return s.adopt(ctx, boundary) }); err != nil {
		t.Fatal(err)
	}
	_, err := h.pool.Exec(h.ctx, "UPDATE ip_artifacts SET content_bytes=$2 WHERE content_sha256=$1", boundary.sha, []byte("mutated"))
	expectState(t, err, "23514")

	crlf := artifact{raw: []byte("{\r\n  \"metadata\":\"synthetic\"\r\n}\r\n")}
	crlf.sha = sha(crlf.raw)
	if err := h.run(func(ctx context.Context, s store) error { return s.adopt(ctx, crlf) }); err != nil {
		t.Fatal(err)
	}
	expectCount(t, h, 1, "SELECT count(*) FROM ip_artifacts WHERE content_sha256=$1 AND content_bytes=$2", crlf.sha, crlf.raw)

	p := fixturePrepared(t, 501)
	mustAdmit(t, h, baseRequest(), p)
	for _, sql := range []string{
		"UPDATE ip_sessions SET native_origin_id=NULL WHERE id=501",
		"UPDATE ip_sessions SET owner_id=8 WHERE id=501",
		"UPDATE ip_origins SET profile_id='replacement' WHERE session_id=501",
		"UPDATE ip_requests SET resource_id=NULL WHERE resource_id=501",
	} {
		_, err := h.pool.Exec(h.ctx, sql)
		expectState(t, err, "23514")
	}
	_, err = h.pool.Exec(h.ctx, "DELETE FROM ip_artifacts WHERE content_sha256=$1", p.terms.sha)
	expectState(t, err, "23503")

	t.Run("corrupt-existing-row-is-not-on-conflict-success", func(t *testing.T) {
		h := setup(t)
		a := artifact{raw: []byte("original")}
		a.sha = sha(a.raw)
		// Simulate corrupted historical storage by disabling only the owned fixture CHECK.
		_, err := h.pool.Exec(h.ctx, `ALTER TABLE ip_artifacts DROP CONSTRAINT ip_artifact_digest`)
		if err != nil {
			t.Fatal(err)
		}
		_, err = h.pool.Exec(h.ctx, "INSERT INTO ip_artifacts(content_sha256,content_bytes,byte_count) VALUES($1,$2,$3)", a.sha, []byte("different"), 9)
		if err != nil {
			t.Fatal(err)
		}
		err = h.run(func(ctx context.Context, s store) error { return s.adopt(ctx, a) })
		if !errors.Is(err, errIntegrity) {
			t.Fatalf("conflict row was not compared: %v", err)
		}
		expectCount(t, h, 1, "SELECT count(*) FROM ip_artifacts WHERE content_bytes=$1", []byte("different"))
	})
}

func TestPreparedEvidenceBudget_ExactBoundaryAndOverflow(t *testing.T) {
	h := setup(t)
	p := fixturePrepared(t, 1201)
	p.evidence.raw = append(p.evidence.raw, bytes.Repeat([]byte(" "), 65536-len(p.evidence.raw))...)
	p.evidence.sha = sha(p.evidence.raw)
	var manifest map[string]any
	if err := json.Unmarshal(p.manifest.raw, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["profiles"].([]any)[0].(map[string]any)["approvalEvidenceSha256"] = p.evidence.sha
	var err error
	p.manifest.raw, err = json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	p.manifest.sha = sha(p.manifest.raw)
	result := mustAdmit(t, h, baseRequest(), p)
	if result.evidence != p.evidence.sha {
		t.Fatal("exact evidence boundary changed the selected evidence")
	}
	expectCount(t, h, 1, "SELECT count(*) FROM ip_artifacts WHERE content_sha256=$1 AND byte_count=65536", p.evidence.sha)

	tooLarge := fixturePrepared(t, 1202)
	tooLarge.evidence.raw = append(tooLarge.evidence.raw, bytes.Repeat([]byte(" "), 65537-len(tooLarge.evidence.raw))...)
	tooLarge.evidence.sha = sha(tooLarge.evidence.raw)
	req := baseRequest()
	req.key = "oversize-evidence"
	if result, err := h.admit(req, &tooLarge, nil); !errors.Is(err, errBudget) || result != (receipt{}) {
		t.Fatalf("over-budget evidence accepted: %v", err)
	}
	expectCount(t, h, 1, "SELECT count(*) FROM ip_requests")
}
