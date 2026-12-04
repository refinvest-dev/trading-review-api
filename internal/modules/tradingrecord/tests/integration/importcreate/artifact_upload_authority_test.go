package importcreate_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func TestArtifactUploadMemberGateBeforeReading(t *testing.T) {
	h := admissionSetup(t)
	options, cmd := uploadFixture(t, h)
	uploader := makeUploader(t, h.pool, h.runner, options)

	assertRejected := func(revision int64, want error) {
		t.Helper()
		source := bytes.NewReader(fixtureCSV)
		before := h.ids.Load()
		if _, err := uploader.Upload(h.ctx, cmd, revision, source); !errors.Is(err, want) {
			t.Fatalf("upload returned %v, want %v", err, want)
		}
		if source.Len() != len(fixtureCSV) || h.ids.Load() != before {
			t.Fatal("rejected upload read the source or allocated an Artifact ID")
		}
		assertNoRawCandidate(t, h)
		assertObjectCount(t, options.Root, 0)
	}

	assertRejected(0, importartifact.ErrAuthorityUnavailable)
	assertRejected(2, importartifact.ErrAuthorityUnavailable)
	if _, err := h.other.Exec(h.ctx, `UPDATE auth_member_access SET allowed=false,revision=2 WHERE member_id=$1`, owner); err != nil {
		t.Fatal(err)
	}
	assertRejected(1, importartifact.ErrAuthorityDenied)

	if _, err := h.pool.Exec(h.ctx, `DROP FUNCTION lock_trading_import_upload_member(bigint,bigint)`); err != nil {
		t.Fatal(err)
	}
	assertRejected(1, importartifact.ErrAuthorityUnavailable)
}

func TestArtifactUploadRechecksMemberAfterStorage(t *testing.T) {
	cases := []struct {
		name     string
		allowed  bool
		existing bool
		want     error
	}{
		{name: "revoked before registration", want: importartifact.ErrAuthorityDenied},
		{name: "revision changes before replay", allowed: true, existing: true, want: importartifact.ErrAuthorityUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := admissionSetup(t)
			options, cmd := uploadFixture(t, h)
			active := false
			wrap := options.WrapDEK
			options.WrapDEK = func(ctx context.Context, id int64, dek []byte) (string, []byte, error) {
				if active {
					update, cancel := context.WithTimeout(ctx, 3*time.Second)
					defer cancel()
					_, err := h.other.Exec(update, `UPDATE auth_member_access SET allowed=$1,revision=2 WHERE member_id=$2`, tc.allowed, owner)
					if err != nil {
						t.Fatalf("Member change was blocked during file preparation: %v", err)
					}
				}
				return wrap(ctx, id, dek)
			}
			uploader := makeUploader(t, h.pool, h.runner, options)
			wantArtifacts := 0
			if tc.existing {
				initial, err := uploader.Upload(h.ctx, cmd, 1, bytes.NewReader(fixtureCSV))
				if err != nil || !initial.Created {
					t.Fatalf("could not seed original artifact: %v", err)
				}
				wantArtifacts = 1
			}
			var versionBefore int64
			if err := h.pool.QueryRow(h.ctx, `SELECT version FROM trading_import_sessions WHERE id=$1::text::bigint`, cmd.SessionID).Scan(&versionBefore); err != nil {
				t.Fatal(err)
			}

			active = true
			if _, err := uploader.Upload(h.ctx, cmd, 1, bytes.NewReader(fixtureCSV)); !errors.Is(err, tc.want) {
				t.Fatalf("upload accepted a stale Member authorization: %v", err)
			}
			assertNoRawCandidate(t, h)
			assertObjectCount(t, options.Root, wantArtifacts)
			var artifacts, mappings int
			var version int64
			err := h.pool.QueryRow(h.ctx, `
SELECT (SELECT count(*) FROM trading_source_artifacts),
       (SELECT count(*) FROM trading_idempotency WHERE operation_id='uploadTradingImportArtifact'),
       (SELECT version FROM trading_import_sessions WHERE id=$1::text::bigint)`, cmd.SessionID).Scan(&artifacts, &mappings, &version)
			if err != nil || artifacts != wantArtifacts || mappings != wantArtifacts || version != versionBefore {
				t.Fatalf("denied registration changed artifacts, mappings or Session: %d, %d, %d, %v", artifacts, mappings, version, err)
			}
		})
	}
}

func TestArtifactRegistrationHoldsMemberLockThroughCommit(t *testing.T) {
	h := admissionSetup(t)
	options, cmd := uploadFixture(t, h)
	config := h.pool.Config()
	blocked := false
	config.ConnConfig.Tracer = importQueryStart(func(data pgx.TraceQueryStartData) {
		if !strings.Contains(data.SQL, "INSERT INTO trading_source_artifacts") {
			return
		}

		var id int64
		err := h.other.QueryRow(h.ctx, `SELECT member_id FROM auth_member_access WHERE member_id=$1 FOR UPDATE NOWAIT`, owner).Scan(&id)
		var conflict *pgconn.PgError
		if !errors.As(err, &conflict) || conflict.Code != "55P03" {
			t.Errorf("Member change could lock the row during registration: %v", err)
		}
		blocked = true
	})
	pool, err := pgxpool.NewWithConfig(h.ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	runner, err := database.NewRunner(pool, database.Options{
		CleanupTimeout: 3 * time.Second,
		ObserveCleanup: func(error) { t.Error("registration cleanup failed") },
	})
	if err != nil {
		t.Fatal(err)
	}
	uploader := makeUploader(t, pool, runner, options)
	if result, err := uploader.Upload(h.ctx, cmd, 1, bytes.NewReader(fixtureCSV)); err != nil || !result.Created || !blocked {
		t.Fatalf("registration did not finish under the Member lock: %v", err)
	}

	update, cancel := context.WithTimeout(h.ctx, 3*time.Second)
	defer cancel()
	if _, err := h.other.Exec(update, `UPDATE auth_member_access SET allowed=false,revision=2 WHERE member_id=$1`, owner); err != nil {
		t.Fatal("Member lock was not released at commit:", err)
	}
	assertNoRawCandidate(t, h)
	assertObjectCount(t, options.Root, 1)
}
