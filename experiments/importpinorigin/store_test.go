package importpinorigin_test

import (
	"bytes"
	"context"
	"errors"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type store struct {
	pool                *pgxpool.Pool
	scope               *database.Scope
	afterArtifactInsert func(context.Context, string) error
}

type request struct {
	owner       int64
	book        int64
	key         string
	fingerprint string
}

type receipt struct {
	id       int64
	book     int64
	policy   string
	pin      string
	rule     string
	profile  string
	manifest string
	evidence string
	termsID  string
	termsSHA string
}

type checkpoint func(string) error

func at(hook checkpoint, stage string) error {
	if hook != nil {
		return hook(stage)
	}
	return nil
}

func (s store) guard(ctx context.Context, req request) error {
	var account int64
	if err := s.scope.Scan(ctx, s.pool, "SELECT account_id FROM ip_books WHERE id=$1 AND owner_id=$2",
		[]any{req.book, req.owner}, &account); err != nil {
		return err
	}

	var blocked bool
	if err := s.scope.Scan(ctx, s.pool, "SELECT blocked FROM ip_accounts WHERE id=$1 AND owner_id=$2 FOR UPDATE",
		[]any{account, req.owner}, &blocked); err != nil {
		return err
	}
	if blocked {
		return errBlocked
	}
	if err := s.scope.Scan(ctx, s.pool, "SELECT blocked FROM ip_books WHERE id=$1 AND owner_id=$2 AND account_id=$3 FOR UPDATE",
		[]any{req.book, req.owner, account}, &blocked); err != nil {
		return err
	}
	if blocked {
		return errBlocked
	}
	return nil
}

func (s store) adopt(ctx context.Context, a artifact) error {
	if err := validArtifact(a, 262144); err != nil {
		return err
	}
	_, err := s.scope.Exec(ctx, s.pool, `INSERT INTO ip_artifacts(content_sha256,content_bytes,byte_count)
VALUES($1,$2,$3) ON CONFLICT(content_sha256) DO NOTHING`, a.sha, a.raw, len(a.raw))
	if err != nil {
		return err
	}

	if s.afterArtifactInsert != nil {
		if err := s.afterArtifactInsert(ctx, a.sha); err != nil {
			return err
		}
	}

	var raw []byte
	var size int64
	if err := s.scope.Scan(ctx, s.pool, "SELECT content_bytes,byte_count FROM ip_artifacts WHERE content_sha256=$1 FOR UPDATE",
		[]any{a.sha}, &raw, &size); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errRetry // A concurrent GC may win between the two statements.
		}
		return err
	}
	if size != int64(len(a.raw)) || !bytes.Equal(raw, a.raw) || sha(raw) != a.sha {
		return errIntegrity
	}
	return nil
}

func (s store) admit(ctx context.Context, req request, p *prepared, hook checkpoint) (receipt, error) {
	inserted, err := s.scope.Exec(ctx, s.pool, `INSERT INTO ip_requests(owner_id,request_key,fingerprint)
VALUES($1,$2,$3) ON CONFLICT(owner_id,request_key) DO NOTHING`, req.owner, req.key, req.fingerprint)
	if err != nil {
		return receipt{}, err
	}

	var fingerprint string
	var resource pgtype.Int8
	if err := s.scope.Scan(ctx, s.pool, `SELECT fingerprint,resource_id FROM ip_requests
WHERE owner_id=$1 AND request_key=$2 FOR UPDATE`, []any{req.owner, req.key}, &fingerprint, &resource); err != nil {
		return receipt{}, err
	}
	if err := s.guard(ctx, req); err != nil {
		return receipt{}, err
	}

	if fingerprint != req.fingerprint {
		return receipt{}, errConflict
	}
	if resource.Valid {
		return s.load(ctx, req, resource.Int64) // No current candidate/provider validation on replay.
	}
	if inserted == 0 {
		return receipt{}, errIntegrity // A committed incomplete mapping is not permission to create.
	}

	if p == nil {
		return receipt{}, errUnready
	}
	if err := validatePrepared(*p); err != nil {
		return receipt{}, err
	}
	if err := at(hook, "namespace"); err != nil {
		return receipt{}, err
	}

	artifacts := []artifact{p.manifest, p.evidence, p.terms}
	sort.Slice(artifacts, func(i, j int) bool { return artifacts[i].sha < artifacts[j].sha })
	for _, a := range artifacts {
		if err := s.adopt(ctx, a); err != nil {
			return receipt{}, err
		}
	}
	if err := at(hook, "artifacts"); err != nil {
		return receipt{}, err
	}

	_, err = s.scope.Exec(ctx, s.pool, `INSERT INTO ip_sessions(id,owner_id,book_id,native_origin_id,policy_json,pin_json)
VALUES($1,$2,$3,$1,$4,$5)`, p.id, req.owner, req.book, p.policy, p.pin)
	if err != nil {
		return receipt{}, err
	}
	if err := at(hook, "session"); err != nil {
		return receipt{}, err
	}
	_, err = s.scope.Exec(ctx, s.pool, `INSERT INTO ip_origins
(session_id,owner_id,hash_rule,manifest_sha256,profile_id,evidence_sha256,terms_id,terms_sha256)
VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, p.id, req.owner, p.rule, p.manifest.sha, p.profile, p.evidence.sha, p.termsID, p.terms.sha)
	if err != nil {
		return receipt{}, err
	}
	if err := at(hook, "origin"); err != nil {
		return receipt{}, err
	}

	n, err := s.scope.Exec(ctx, s.pool, `UPDATE ip_requests SET resource_id=$3
WHERE owner_id=$1 AND request_key=$2 AND resource_id IS NULL`, req.owner, req.key, p.id)
	if err != nil {
		return receipt{}, err
	}
	if n != 1 {
		return receipt{}, errIntegrity
	}
	if err := at(hook, "complete"); err != nil {
		return receipt{}, err
	}

	result, err := s.load(ctx, req, p.id)
	if err != nil {
		return receipt{}, err
	}
	if err := at(hook, "before-commit"); err != nil {
		return receipt{}, err
	}
	return result, nil
}

func (s store) load(ctx context.Context, req request, id int64) (receipt, error) {
	var result receipt
	var native int64
	var manifest, evidence []byte
	err := s.scope.Scan(ctx, s.pool, `SELECT s.id,s.book_id,s.policy_json,s.pin_json,s.native_origin_id,
o.hash_rule,o.profile_id,o.manifest_sha256,o.evidence_sha256,o.terms_id,o.terms_sha256,m.content_bytes,e.content_bytes
FROM ip_sessions s
JOIN ip_origins o ON (o.session_id,o.owner_id)=(s.id,s.owner_id)
JOIN ip_artifacts m ON m.content_sha256=o.manifest_sha256
JOIN ip_artifacts e ON e.content_sha256=o.evidence_sha256
WHERE s.id=$1 AND s.owner_id=$2 FOR UPDATE OF s`, []any{id, req.owner},
		&result.id, &result.book, &result.policy, &result.pin, &native,
		&result.rule, &result.profile, &result.manifest, &result.evidence, &result.termsID, &result.termsSHA, &manifest, &evidence)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return receipt{}, errIntegrity
		}
		return receipt{}, err
	}

	if native != id || result.book != req.book {
		return receipt{}, errIntegrity
	}
	p := prepared{
		id:       id,
		pin:      result.pin,
		policy:   result.policy,
		rule:     result.rule,
		profile:  result.profile,
		termsID:  result.termsID,
		manifest: artifact{sha: result.manifest, raw: manifest},
		evidence: artifact{sha: result.evidence, raw: evidence},
		terms:    artifact{sha: result.termsSHA},
	}
	if err := validateMetadata(p); err != nil {
		return receipt{}, err
	}
	return result, nil
}

func (s store) gc(ctx context.Context, digest string) (bool, error) {
	var found string
	if err := s.scope.Scan(ctx, s.pool, "SELECT content_sha256 FROM ip_artifacts WHERE content_sha256=$1 FOR UPDATE",
		[]any{digest}, &found); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}

	// A new READ COMMITTED statement after the row lock observes committed adopters.
	var referenced bool
	if err := s.scope.Scan(ctx, s.pool, `SELECT EXISTS(SELECT 1 FROM ip_origins
WHERE manifest_sha256=$1 OR evidence_sha256=$1 OR terms_sha256=$1)`, []any{digest}, &referenced); err != nil {
		return false, err
	}
	if referenced {
		return false, nil
	}
	n, err := s.scope.Exec(ctx, s.pool, "DELETE FROM ip_artifacts WHERE content_sha256=$1", digest)
	return n == 1, err
}
