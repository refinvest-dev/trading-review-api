package importcreate_test

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	analysis "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/analyticsinput"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/preparation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/input"
	analysisprep "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	recordadmission "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisadmission"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/revisionfiles"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	testpostgres "github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

// D8/D9 unit U1: the input files of an admitted Run are built from its Revision, kept encrypted and bound
// to it. The acceptance criteria are AIW-A01 to AIW-A08 of the design.

const (
	ledgerFile   = "ledgerRevisionContent"
	manifestFile = "reconciliationManifest"
)

type preparationRig struct {
	analysisRig
	root, workspace, keyFile string
	kek                      []byte
}

func newPreparationRig(t *testing.T) preparationRig {
	t.Helper()

	return preparationOn(t, newAnalysisRig(t))
}

func preparationOn(t *testing.T, a analysisRig) preparationRig {
	t.Helper()
	a.installMigrations(t, "analysis/0007_input_artifacts.sql", "analysis/0009_dispatch_submission.sql")

	r := preparationRig{analysisRig: a, root: t.TempDir(), workspace: t.TempDir(), kek: make([]byte, 32)}
	for _, directory := range []string{"control", "data"} {
		if err := os.Mkdir(filepath.Join(r.workspace, directory), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := rand.Read(r.kek); err != nil {
		t.Fatal(err)
	}
	r.keyFile = filepath.Join(t.TempDir(), "input.key")
	if err := os.WriteFile(r.keyFile, r.kek, 0o600); err != nil {
		t.Fatal(err)
	}

	return r
}

// composed is the capability as bootstrap composes it.
func (r preparationRig) composed(t *testing.T, maxBytes int64) *analysisprep.Preparation {
	t.Helper()
	capability, release, err := bootstrap.NewAnalysisPreparation(r.pool, r.runner, bootstrap.AnalysisPreparationSettings{
		Root: r.root, WorkspaceRoot: r.workspace, KeyFile: r.keyFile, KeyVersion: "input-v1", MaxBytes: maxBytes,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)

	return capability
}

// options are the same parts with the wrapping of bootstrap repeated here, so that a test can replace one.
func (r preparationRig) options(t *testing.T) analysisprep.Options {
	t.Helper()

	return preparationOptions(t, r.pool, r.runner, r.root, r.workspace, r.kek)
}

func preparationOptions(t *testing.T, pool *pgxpool.Pool, runner *database.Runner, root, workspace string,
	kek []byte,
) analysisprep.Options {
	t.Helper()
	module, err := tradingrecord.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := module.NewAnalyticsRevisionReader(runner)
	if err != nil {
		t.Fatal(err)
	}
	build, err := input.NewBuilder(reader, input.Options{})
	if err != nil {
		t.Fatal(err)
	}
	guard, release, err := tradingrecord.OpenRevisionFileGuard(workspace)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	aead := aeadOf(t, kek)

	return analysisprep.Options{
		Pool: pool, Runner: runner, Build: build, Guard: guard, Root: root,
		BindSource: func(scope *database.Scope) record.LockSource { return recordadmission.Bind(pool, scope) },
		WrapDEK: func(_ context.Context, name string, dek []byte) (string, []byte, error) {
			return "input-v1", aead.Seal(nil, nil, dek, []byte(name)), nil
		},
		UnwrapDEK: func(_ context.Context, name, _ string, wrapped []byte) ([]byte, error) {
			return aead.Open(nil, nil, wrapped, []byte(name))
		},
	}
}

func assemble(t *testing.T, options analysisprep.Options) *analysisprep.Preparation {
	t.Helper()
	capability, err := analysisprep.New(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(capability.Close)

	return capability
}

func aeadOf(t *testing.T, key []byte) cipher.AEAD {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		t.Fatal(err)
	}

	return aead
}

// admitted returns a PENDING Run. Another end of the analysis period gives another Run of the same Revision.
func (r preparationRig) admitted(t *testing.T, key, end string) analysis.Run {
	t.Helper()
	cmd := r.command(key)
	cmd.AnalysisConfig = replaced(t, analysisConfigJSON, `"2025-02-01T00:00:00Z"`, `"`+end+`T00:00:00Z"`)

	return r.mustAdmit(t, cmd)
}

// unclaimed prepares a Run that no Worker claimed.
func unclaimed(runID int64) contract.Claim { return contract.Claim{RunID: runID} }

func (r preparationRig) mustBind(t *testing.T, capability *analysisprep.Preparation, runID int64) contract.Input {
	t.Helper()
	result, err := capability.Prepare(r.ctx, unclaimed(runID))
	if err != nil || result.State != contract.Bound || result.Failure != nil || result.Input == nil {
		t.Fatalf("prepare %d = %+v %+v, %v", runID, result, result.Failure, err)
	}

	return *result.Input
}

func (r preparationRig) mustEnd(t *testing.T, capability *analysisprep.Preparation, runID int64, want contract.Result) {
	t.Helper()
	got, err := capability.Prepare(r.ctx, unclaimed(runID))
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("prepare %d = %+v %+v, %v; want %+v %+v", runID, got, got.Failure, err, want, want.Failure)
	}
}

func failure(code string, retryable bool) contract.Result {
	return contract.Result{State: contract.Failed, Failure: &contract.Failure{Code: code, Retryable: retryable}}
}

var obsoleteResult = contract.Result{State: contract.Obsolete}

// onDisk returns every file below the root by its slash path.
func (r preparationRig) onDisk(t *testing.T) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	err := filepath.WalkDir(r.root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(r.root, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(relative)] = content

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return files
}

func (r preparationRig) mustHaveRows(t *testing.T, files, bindings int) {
	t.Helper()
	gotFiles := r.count(t, `SELECT count(*) FROM trading_analysis_input_files`)
	gotBindings := r.count(t, `SELECT count(*) FROM trading_analysis_input_bindings`)
	if gotFiles != files || gotBindings != bindings {
		t.Fatalf("rows: %d files %d bindings, want %d and %d", gotFiles, gotBindings, files, bindings)
	}
}

// mustHoldPair reads both files the way a reader of the format does and compares them with the bound input.
func (r preparationRig) mustHoldPair(t *testing.T, bound contract.Input) map[string][]byte {
	t.Helper()
	plaintexts := map[string][]byte{}
	for role, artifact := range map[string]analyticsinput.Artifact{
		ledgerFile: bound.LedgerRevisionContent, manifestFile: bound.ReconciliationManifest,
	} {
		var wrapped []byte
		var size int64
		var digest string
		if err := r.pool.QueryRow(r.ctx, `SELECT wrapped_dek,byte_size,sha256 FROM trading_analysis_input_files
WHERE revision_id=$1::uuid AND role=$2`, bound.RevisionID, role).Scan(&wrapped, &size, &digest); err != nil {
			t.Fatal(err)
		}
		name := bound.RevisionID + ":" + role
		dek, err := aeadOf(t, r.kek).Open(nil, nil, wrapped, []byte("analysis-input:"+name))
		if err != nil {
			t.Fatal("unwrap", role, err)
		}
		stored, err := os.ReadFile(filepath.Join(r.root, bound.RevisionID, role+"-"+digest+".json"))
		if err != nil || string(stored[:4]) != "RIA3" {
			t.Fatal("stored file", role, err)
		}
		plaintext, err := aeadOf(t, dek).Open(nil, nil, stored[4:], []byte(name))
		if err != nil {
			t.Fatal("decrypt", role, err)
		}
		sum := sha256.Sum256(plaintext)
		if hex.EncodeToString(sum[:]) != digest || digest != artifact.SHA256 || int64(len(plaintext)) != size ||
			size != artifact.ByteSize || artifact.CoreReferenceID != name+":v1" || artifact.MediaType == "" {
			t.Fatalf("%s does not match its row and binding: %+v %d %s", role, artifact, size, digest)
		}
		plaintexts[role] = plaintext
	}

	return plaintexts
}

// filePath is the published path of one role below the root.
func filePath(bound contract.Input, role string) string {
	artifact := bound.LedgerRevisionContent
	if role == manifestFile {
		artifact = bound.ReconciliationManifest
	}

	return bound.RevisionID + "/" + role + "-" + artifact.SHA256 + ".json"
}

func (r preparationRig) runVersion(t *testing.T, id int64) (version int) {
	t.Helper()
	if err := r.pool.QueryRow(r.ctx, `SELECT version FROM trading_analysis_runs
WHERE id=$1 AND status='PENDING' AND progress_stage='QUEUED' AND failure_code IS NULL`, id).Scan(&version); err != nil {
		t.Fatal(err)
	}

	return version
}

// AIW-A01, AIW-A03 and AIW-A07: one pair of encrypted files per Revision, shared by its Runs.
func TestAnalysisPreparationKeepsOnePairPerRevision(t *testing.T) {
	r := newPreparationRig(t)
	capability := r.composed(t, 0)
	first := r.admitted(t, "first", "2025-02-01")

	bound := r.mustBind(t, capability, first.ID)
	r.mustHaveRows(t, 2, 1)
	plaintexts := r.mustHoldPair(t, bound)
	disk := r.onDisk(t)
	if len(disk) != 2 || bound.RunID != first.ID || bound.RevisionID != r.revision ||
		len(bound.AnalysisInputHash) != 64 || len(bound.CapabilitySnapshot) == 0 || len(bound.InputIdentityJSON) == 0 {
		t.Fatalf("%d files, %+v", len(disk), bound)
	}

	// Nothing on disk is readable and no path names the owner, a symbol or a file the user uploaded.
	path := regexp.MustCompile(`^` + r.revision + `/(ledgerRevisionContent|reconciliationManifest)-[0-9a-f]{64}\.json$`)
	for name, content := range disk {
		if !path.MatchString(name) || strings.Contains(name, strconv.FormatInt(owner, 10)) {
			t.Fatal("path", name)
		}
		for role, plaintext := range plaintexts {
			if bytes.Contains(content, plaintext[:32]) || bytes.Contains(content, []byte(`"schemaVersion"`)) {
				t.Fatal("plaintext on disk", name, role)
			}
		}
	}
	// The row holds only the wrapped key: a 32-byte key in a 60-byte envelope.
	if n := r.count(t, `SELECT count(*) FROM trading_analysis_input_files WHERE octet_length(wrapped_dek)=60`); n != 2 {
		t.Fatal("wrapped keys", n)
	}
	if version := r.runVersion(t, first.ID); version != 1 {
		t.Fatal("version of a bound Run", version)
	}

	// The same Run again gives the same answer and writes nothing.
	if again := r.mustBind(t, capability, first.ID); !reflect.DeepEqual(again, bound) {
		t.Fatalf("replay %+v, want %+v", again, bound)
	}
	// Another Run of the Revision only gets its own binding.
	second := r.admitted(t, "second", "2025-03-01")
	other := r.mustBind(t, capability, second.ID)
	r.mustHaveRows(t, 2, 2)
	if other.LedgerRevisionContent != bound.LedgerRevisionContent ||
		other.ReconciliationManifest != bound.ReconciliationManifest || other.AnalysisInputHash == bound.AnalysisInputHash {
		t.Fatalf("%+v and %+v", other, bound)
	}
	if after := r.onDisk(t); !reflect.DeepEqual(after, disk) || r.runVersion(t, first.ID) != 1 {
		t.Fatal("files were written again")
	}

	// A third Run over an empty root of another copy of the service makes the same bytes.
	third := r.admitted(t, "third", "2025-04-01")
	rebuilt := r
	rebuilt.root = t.TempDir()
	rebuiltInput := rebuilt.mustBind(t, rebuilt.composed(t, 0), third.ID)
	if rebuiltInput.LedgerRevisionContent != bound.LedgerRevisionContent ||
		rebuiltInput.ReconciliationManifest != bound.ReconciliationManifest {
		t.Fatalf("%+v", rebuiltInput)
	}
	for role, plaintext := range rebuilt.mustHoldPair(t, rebuiltInput) {
		if !bytes.Equal(plaintext, plaintexts[role]) {
			t.Fatal("rebuilt bytes differ", role)
		}
	}
}

// AIW-A03: a file of the role with another hash is never overwritten.
func TestAnalysisPreparationRefusesAnotherFileOfTheRole(t *testing.T) {
	r := newPreparationRig(t)
	run := r.admitted(t, "key", "2025-02-01")
	directory := filepath.Join(r.root, r.revision)
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	other := manifestFile + "-" + strings.Repeat("a", 64) + ".json"
	if err := os.WriteFile(filepath.Join(directory, other), []byte("other bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	r.mustEnd(t, r.composed(t, 0), run.ID, failure(contract.CodeContentHash, false))
	r.mustHaveRows(t, 0, 0)
	if disk := r.onDisk(t); len(disk) != 1 || string(disk[r.revision+"/"+other]) != "other bytes" {
		t.Fatal("files", len(disk))
	}
}

// AIW-A04: the limit applies to each file while it is written.
func TestAnalysisPreparationStopsAtTheSizeLimit(t *testing.T) {
	r := newPreparationRig(t)
	sizes := r.mustBind(t, r.composed(t, 0), r.admitted(t, "measure", "2025-02-01").ID)
	largest := max(sizes.LedgerRevisionContent.ByteSize, sizes.ReconciliationManifest.ByteSize)
	run := r.admitted(t, "key", "2025-03-01")

	for name, limit := range map[string]int64{"one byte short": largest - 1, "far too small": 16} {
		limited := r
		limited.root = t.TempDir()
		t.Run(name, func(t *testing.T) {
			limited.mustEnd(t, limited.composed(t, limit), run.ID, failure(contract.CodeInputTooLarge, false))
			if disk := limited.onDisk(t); len(disk) != 0 {
				t.Fatal("files", len(disk))
			}
		})
	}
	r.mustHaveRows(t, 2, 1)

	// A file of exactly the limit passes.
	r.mustBind(t, r.composed(t, largest), run.ID)
}

// AIW-A06: a lost or damaged file is made again with the same key and bytes; other bytes fail the Run.
func TestAnalysisPreparationRestoresDamagedFiles(t *testing.T) {
	r := newPreparationRig(t)
	capability := r.composed(t, 0)
	run := r.admitted(t, "key", "2025-02-01")
	bound := r.mustBind(t, capability, run.ID)
	want := r.mustHoldPair(t, bound)

	ledger := filepath.Join(r.root, filepath.FromSlash(filePath(bound, ledgerFile)))
	manifest := filepath.Join(r.root, filepath.FromSlash(filePath(bound, manifestFile)))
	rewrite := func(path string, change func([]byte) []byte) {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, change(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, damage := range map[string]func(){
		"removed": func() {
			if err := os.Remove(ledger); err != nil {
				t.Fatal(err)
			}
		},
		"directory removed": func() {
			if err := os.RemoveAll(filepath.Dir(ledger)); err != nil {
				t.Fatal(err)
			}
		},
		"truncated": func() { rewrite(manifest, func(b []byte) []byte { return b[:len(b)-1] }) },
		"extended":  func() { rewrite(ledger, func(b []byte) []byte { return append(b, 0) }) },
		"same size, other content": func() {
			rewrite(ledger, func(b []byte) []byte { b[len(b)-1] ^= 1; return b })
		},
		"other magic": func() { rewrite(manifest, func(b []byte) []byte { b[0] = 'X'; return b }) },
	} {
		t.Run(name, func(t *testing.T) {
			damage()
			if restored := r.mustBind(t, capability, run.ID); !reflect.DeepEqual(restored, bound) {
				t.Fatalf("%+v", restored)
			}
			for role, plaintext := range r.mustHoldPair(t, bound) {
				if !bytes.Equal(plaintext, want[role]) {
					t.Fatal("restored bytes differ", role)
				}
			}
			if n := len(r.onDisk(t)); n != 2 || r.runVersion(t, run.ID) != 1 {
				t.Fatal("files", n)
			}
		})
	}

	// A wrapped key that cannot be opened is a fault of the configuration, not a damaged file to overwrite.
	before := r.onDisk(t)
	broken := r.options(t)
	broken.UnwrapDEK = func(context.Context, string, string, []byte) ([]byte, error) { return nil, errors.New("no key") }
	if result, err := assemble(t, broken).Prepare(r.ctx, unclaimed(run.ID)); !errors.Is(err, contract.ErrUnavailable) {
		t.Fatalf("%+v %v", result, err)
	}
	if !reflect.DeepEqual(r.onDisk(t), before) {
		t.Fatal("files changed without the key")
	}

	// Rows that describe other bytes stand for a builder that no longer makes the bound ones.
	if err := os.Remove(ledger); err != nil {
		t.Fatal(err)
	}
	left := r.onDisk(t)
	for code, change := range map[string]string{
		contract.CodeContentLength: `byte_size=byte_size+1`,
		contract.CodeContentHash:   `sha256=repeat('b',64)`,
	} {
		t.Run(code, func(t *testing.T) {
			r.exec(t, `UPDATE trading_analysis_input_files SET `+change+` WHERE role=$1`, ledgerFile)
			r.mustEnd(t, capability, run.ID, failure(code, false))
			if !reflect.DeepEqual(r.onDisk(t), left) {
				t.Fatal("files were written for other bytes")
			}
			r.exec(t, `UPDATE trading_analysis_input_files SET byte_size=$2,sha256=$3 WHERE role=$1`,
				ledgerFile, bound.LedgerRevisionContent.ByteSize, bound.LedgerRevisionContent.SHA256)
		})
	}
	r.mustBind(t, capability, run.ID)
}

// AIW-A08: the deadline and the failures of the input builder map as D9-5 and ADR-105 say.
func TestAnalysisPreparationFailureCodes(t *testing.T) {
	r := newPreparationRig(t)
	run := r.admitted(t, "key", "2025-02-01")

	for name, tc := range map[string]struct {
		err  error
		want contract.Result
	}{
		"unsupported": {analyticsinput.ErrUnsupported, failure(contract.CodeSchemaUnsupported, false)},
		"evidence":    {analyticsinput.ErrEvidenceReference, failure(contract.CodeEvidenceReference, false)},
		"integrity":   {analyticsinput.ErrIntegrity, failure(contract.CodeInternal, false)},
		"not found":   {analyticsinput.ErrNotFound, obsoleteResult},
	} {
		t.Run(name, func(t *testing.T) {
			options := r.options(t)
			options.Build = func(context.Context, analyticsinput.Command, io.Writer, io.Writer) (
				analyticsinput.Result, error,
			) {
				return analyticsinput.Result{}, tc.err
			}
			r.mustEnd(t, assemble(t, options), run.ID, tc.want)
		})
	}

	// A temporary failure decides nothing.
	options := r.options(t)
	options.Build = func(context.Context, analyticsinput.Command, io.Writer, io.Writer) (analyticsinput.Result, error) {
		return analyticsinput.Result{}, analyticsinput.ErrUnavailable
	}
	if result, err := assemble(t, options).Prepare(r.ctx, unclaimed(run.ID)); !errors.Is(err, contract.ErrUnavailable) {
		t.Fatalf("%+v %v", result, err)
	}

	// A stored row that the evidence no longer fits is found by the real builder.
	capability := r.composed(t, 0)
	r.exec(t, `UPDATE trading_analysis_runs SET ledger_content_hash=repeat('c',64) WHERE id=$1`, run.ID)
	r.mustEnd(t, capability, run.ID, failure(contract.CodeInternal, false))
	r.exec(t, `UPDATE trading_analysis_runs SET ledger_content_hash=(SELECT ledger_content_hash
FROM trading_ledger_revisions WHERE id=ledger_revision_id) WHERE id=$1`, run.ID)

	// The deadline is the last moment to start, and only a retry with a new key follows it.
	r.exec(t, `UPDATE trading_analysis_runs SET preparation_deadline_at=clock_timestamp() WHERE id=$1`, run.ID)
	r.mustEnd(t, capability, run.ID, failure(contract.CodeTemporaryDependency, true))
	r.mustHaveRows(t, 0, 0)
	if len(r.onDisk(t)) != 0 {
		t.Fatal("files after failures")
	}

	// A Run that no longer waits, or does not exist, needs nothing.
	r.finish(t, run.ID, "FAILED")
	r.mustEnd(t, capability, run.ID, obsoleteResult)
	r.mustEnd(t, capability, run.ID+999, obsoleteResult)
	if _, err := capability.Prepare(r.ctx, unclaimed(0)); !errors.Is(err, contract.ErrInvalidArgument) {
		t.Fatal(err)
	}
}

// AIW-A02: a commit whose outcome is unknown leaves either the whole binding or none, and the next call
// finishes with the same bytes.
func TestAnalysisPreparationRecoversAnUnknownBindCommit(t *testing.T) {
	for name, mode := range map[string]int32{
		"commit not sent":      testpostgres.CommitNotSent,
		"commit response lost": testpostgres.CommitResponseHidden,
	} {
		t.Run(name, func(t *testing.T) {
			r := newPreparationRig(t)
			run := r.admitted(t, "key", "2025-02-01")
			var wire *testpostgres.CommitWire
			var armed *testpostgres.CommitFaultConn
			commits := 0
			settings := r.pool.Config()
			settings.ConnConfig.Tracer = importQueryStart(func(data pgx.TraceQueryStartData) {
				if data.SQL == "commit" {
					// The first commit reads the state, the second binds.
					if commits++; commits == 2 {
						armed = wire.Arm(mode, nil)
					}
				}
			})
			wire = testpostgres.OpenCommitWire(t, r.ctx, settings)
			runner, err := database.NewRunner(wire.Pool, database.Options{
				CleanupTimeout: 3 * time.Second, ObserveCleanup: func(error) {},
			})
			if err != nil {
				t.Fatal(err)
			}
			options := r.options(t)
			options.Pool, options.Runner = wire.Pool, runner
			options.BindSource = func(scope *database.Scope) record.LockSource {
				return recordadmission.Bind(wire.Pool, scope)
			}

			result, err := assemble(t, options).Prepare(r.ctx, unclaimed(run.ID))
			if !errors.Is(err, contract.ErrOutcomeUnknown) || !reflect.DeepEqual(result, contract.Result{}) ||
				armed == nil || !armed.Triggered() {
				t.Fatalf("lost commit: %+v %v", result, err)
			}
			committed := 0
			if mode == testpostgres.CommitResponseHidden {
				committed = 1
			}
			// The server may still be ending the transaction of the broken connection.
			deadline := time.Now().Add(5 * time.Second)
			for r.count(t, `SELECT count(*) FROM trading_analysis_input_bindings`) != committed &&
				time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			r.mustHaveRows(t, 2*committed, committed)
			// No file has its final name before the outcome is known.
			if disk := r.onDisk(t); len(disk) != 0 {
				t.Fatal("files after an unknown commit", len(disk))
			}

			bound := r.mustBind(t, r.composed(t, 0), run.ID)
			r.mustHaveRows(t, 2, 1)
			r.mustHoldPair(t, bound)
			if len(r.onDisk(t)) != 2 || r.runVersion(t, run.ID) != 1 {
				t.Fatal("not recovered")
			}
		})
	}
}

// The process that the crash test stops. It does nothing in a normal run.
const crashEnvironment = "ANALYSIS_PREPARATION_CRASH"

type exitingLease struct {
	revisionfiles.Lease
	check func()
}

func (l exitingLease) Check() error {
	l.check()
	return l.Lease.Check()
}

// crashAt stops the process at one point of a preparation, as a kill would.
func crashAt(options *analysisprep.Options, point string) {
	const exitCode = 3
	calls := map[string]int{}
	// reached exits on the call of the named step that point asks for.
	reached := func(name string) {
		if calls[name]++; point == name+strconv.Itoa(calls[name]) {
			os.Exit(exitCode)
		}
	}
	unwrap, bindSource, write := options.UnwrapDEK, options.BindSource, options.Guard.Write
	// Each staged file opens its key once.
	options.UnwrapDEK = func(ctx context.Context, name, version string, wrapped []byte) ([]byte, error) {
		reached("stage")
		return unwrap(ctx, name, version, wrapped)
	}
	// The second transaction is the bind, after both temporary files.
	options.BindSource = func(scope *database.Scope) record.LockSource {
		reached("bind")
		return bindSource(scope)
	}
	// The lease is checked before both stages and the bind, then before each publish.
	options.Guard.Write = func(ctx context.Context, revisionID string) (revisionfiles.Lease, error) {
		lease, err := write(ctx, revisionID)
		if err != nil {
			return nil, err
		}
		return exitingLease{lease, func() { reached("lease") }}, nil
	}
}

func TestAnalysisPreparationCrashProcess(t *testing.T) {
	point := os.Getenv(crashEnvironment)
	if point == "" {
		t.Skip("run by TestAnalysisPreparationSurvivesAStoppedProcess")
	}
	ctx := context.Background()
	config, err := pgxpool.ParseConfig(os.Getenv("TRADING_REVIEW_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = os.Getenv(crashEnvironment + "_SCHEMA")
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	runner, err := database.NewRunner(pool, database.Options{CleanupTimeout: 3 * time.Second, ObserveCleanup: func(error) {}})
	if err != nil {
		t.Fatal(err)
	}
	kek, err := os.ReadFile(os.Getenv(crashEnvironment + "_KEY"))
	if err != nil {
		t.Fatal(err)
	}
	runID, err := strconv.ParseInt(os.Getenv(crashEnvironment+"_RUN"), 10, 64)
	if err != nil {
		t.Fatal(err)
	}

	options := preparationOptions(t, pool, runner, os.Getenv(crashEnvironment+"_ROOT"),
		os.Getenv(crashEnvironment+"_WORKSPACE"), kek)
	crashAt(&options, point)
	result, err := assemble(t, options).Prepare(ctx, unclaimed(runID))
	t.Fatalf("the process did not stop at %s: %+v %v", point, result, err)
}

// AIW-A02: a process stopped between any two steps leaves the whole binding or none, and the next call
// finishes with the same bytes.
func TestAnalysisPreparationSurvivesAStoppedProcess(t *testing.T) {
	for name, tc := range map[string]struct {
		point                                  string
		rows, bindings, published, temporaries int
	}{
		"after the first file":  {"stage2", 0, 0, 0, 1},
		"after both files":      {"bind2", 0, 0, 0, 2},
		"after the bind commit": {"lease4", 2, 1, 0, 2},
		"after one publication": {"lease5", 2, 1, 1, 1},
	} {
		t.Run(name, func(t *testing.T) {
			r := newPreparationRig(t)
			run := r.admitted(t, "key", "2025-02-01")
			var schema string
			if err := r.pool.QueryRow(r.ctx, `SELECT current_schema()`).Scan(&schema); err != nil {
				t.Fatal(err)
			}

			process := exec.CommandContext(r.ctx, os.Args[0], "-test.run=^TestAnalysisPreparationCrashProcess$")
			process.Env = append(os.Environ(), crashEnvironment+"="+tc.point, crashEnvironment+"_SCHEMA="+schema,
				crashEnvironment+"_KEY="+r.keyFile, crashEnvironment+"_ROOT="+r.root,
				crashEnvironment+"_WORKSPACE="+r.workspace, crashEnvironment+"_RUN="+strconv.FormatInt(run.ID, 10))
			output, err := process.CombinedOutput()
			var exited *exec.ExitError
			if !errors.As(err, &exited) || exited.ExitCode() != 3 {
				t.Fatalf("process: %v\n%s", err, output)
			}

			// The server rolls back an open transaction of the stopped process on its own; its rows were never
			// visible, and the next call waits for its locks.
			r.mustHaveRows(t, tc.rows, tc.bindings)
			published, temporaries := r.kinds(t)
			if published != tc.published || temporaries != tc.temporaries {
				t.Fatalf("left %d files and %d temporaries", published, temporaries)
			}

			// The stopped process released its lock, so the sweep removes what it left.
			capability := r.composed(t, 0)
			if removed, err := capability.SweepTemporaries(r.ctx); err != nil || removed != tc.temporaries {
				t.Fatalf("sweep %d %v", removed, err)
			}
			bound := r.mustBind(t, capability, run.ID)
			r.mustHaveRows(t, 2, 1)
			r.mustHoldPair(t, bound)
			if published, temporaries := r.kinds(t); published != 2 || temporaries != 0 || r.runVersion(t, run.ID) != 1 {
				t.Fatalf("after recovery: %d files and %d temporaries", published, temporaries)
			}
		})
	}
}

// kinds counts the published and the temporary files.
func (r preparationRig) kinds(t *testing.T) (published, temporaries int) {
	t.Helper()
	for name := range r.onDisk(t) {
		if strings.HasSuffix(name, ".json") {
			published++
		} else {
			temporaries++
		}
	}

	return published, temporaries
}

// pausedBuild lets the given number of builders meet before any of them returns.
func pausedBuild(build analyticsinput.Build, parties int) analyticsinput.Build {
	var meet sync.WaitGroup
	meet.Add(parties)

	return func(ctx context.Context, cmd analyticsinput.Command, ledger, manifest io.Writer) (
		analyticsinput.Result, error,
	) {
		result, err := build(ctx, cmd, ledger, manifest)
		meet.Done()
		meet.Wait()

		return result, err
	}
}

type prepared struct {
	result contract.Result
	err    error
}

func (r preparationRig) startPreparation(capability *analysisprep.Preparation, runID int64) <-chan prepared {
	done := make(chan prepared, 1)
	go func() {
		result, err := capability.Prepare(r.ctx, unclaimed(runID))
		done <- prepared{result, err}
	}()

	return done
}

func mustBeBound(t *testing.T, got prepared) contract.Input {
	t.Helper()
	if got.err != nil || got.result.State != contract.Bound {
		t.Fatalf("%+v %+v %v", got.result, got.result.Failure, got.err)
	}

	return *got.result.Input
}

// AIW-A01 and AIW-A03 under concurrency: both callers build before either stores, as two processes would.
func TestConcurrentAnalysisPreparations(t *testing.T) {
	for name, windows := range map[string][]string{
		"the same Run":             {"2025-02-01"},
		"two Runs of one Revision": {"2025-02-01", "2025-03-01"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newPreparationRig(t)
			var runs []int64
			for _, window := range windows {
				runs = append(runs, r.admitted(t, window, window).ID)
			}
			options := r.options(t)
			options.Build = pausedBuild(options.Build, 2)
			// Two instances share the database, the root and the lock files and nothing in memory.
			one, two := assemble(t, options), assemble(t, options)

			first, second := r.startPreparation(one, runs[0]), r.startPreparation(two, runs[len(runs)-1])
			a, b := mustBeBound(t, <-first), mustBeBound(t, <-second)
			if a.LedgerRevisionContent != b.LedgerRevisionContent || a.ReconciliationManifest != b.ReconciliationManifest ||
				len(runs) == 1 && !reflect.DeepEqual(a, b) {
				t.Fatalf("%+v\n%+v", a, b)
			}
			r.mustHaveRows(t, 2, len(runs))
			r.mustHoldPair(t, a)
			if published, temporaries := r.kinds(t); published != 2 || temporaries != 0 {
				t.Fatalf("%d files and %d temporaries", published, temporaries)
			}
			for _, id := range runs {
				if version := r.runVersion(t, id); version != 1 {
					t.Fatal("version", version)
				}
			}
		})
	}
}

// A sweep leaves the temporary files of a live writer.
func TestAnalysisPreparationSweepSkipsALiveWriter(t *testing.T) {
	r := newPreparationRig(t)
	run := r.admitted(t, "key", "2025-02-01")
	options := r.options(t)
	reached, resume := make(chan struct{}), make(chan struct{})
	bindSource, transactions := options.BindSource, 0
	options.BindSource = func(scope *database.Scope) record.LockSource {
		if transactions++; transactions == 2 {
			close(reached)
			<-resume
		}
		return bindSource(scope)
	}
	running := r.startPreparation(assemble(t, options), run.ID)
	<-reached

	sweeper := r.composed(t, 0)
	removed, err := sweeper.SweepTemporaries(r.ctx)
	_, temporaries := r.kinds(t)
	close(resume)
	if err != nil || removed != 0 || temporaries != 2 {
		t.Fatalf("sweep during a write: %d %v, %d temporaries", removed, err, temporaries)
	}
	mustBeBound(t, <-running)
	if published, temporaries := r.kinds(t); published != 2 || temporaries != 0 {
		t.Fatalf("%d files and %d temporaries", published, temporaries)
	}
}

func newPreparationDeletionRig(t *testing.T) preparationRig {
	t.Helper()

	return preparationOn(t, newAnalysisDeletionRig(t))
}

// AIW-A05: a deletion marker of the Revision stops every write that follows it.
func TestAnalysisPreparationObeysTheDeletionMarker(t *testing.T) {
	for name, markAfterBuild := range map[string]bool{"marked before": false, "marked while building": true} {
		t.Run(name, func(t *testing.T) {
			r := newPreparationRig(t)
			run := r.admitted(t, "key", "2025-02-01")
			key := sha256.Sum256([]byte("REVISION:" + r.revision))
			mark := func() {
				marker := filepath.Join(r.workspace, "control", hex.EncodeToString(key[:])+".deleted")
				if err := os.WriteFile(marker, nil, 0o600); err != nil {
					t.Error(err)
				}
			}
			options := r.options(t)
			if markAfterBuild {
				build := options.Build
				options.Build = func(ctx context.Context, cmd analyticsinput.Command, ledger, manifest io.Writer) (
					analyticsinput.Result, error,
				) {
					result, err := build(ctx, cmd, ledger, manifest)
					mark()
					return result, err
				}
			} else {
				mark()
			}

			r.mustEnd(t, assemble(t, options), run.ID, obsoleteResult)
			r.mustHaveRows(t, 0, 0)
			if disk := r.onDisk(t); len(disk) != 0 {
				t.Fatal("files", len(disk))
			}
		})
	}
}

// AIW-A05 and AIW-A08: a deletion admission that commits first, or between the export and the bind, leaves
// no binding and no file.
func TestAnalysisPreparationAfterADeletionAdmission(t *testing.T) {
	for name, scope := range scopeDeletions() {
		t.Run(name+"/deletion commits first", func(t *testing.T) {
			r := newPreparationDeletionRig(t)
			erase := scope.admit(t, r.analysisRig)
			run := r.admitted(t, "key", "2025-02-01")
			r.mustHaveCounted(t, <-start(erase))

			r.mustEnd(t, r.composed(t, 0), run.ID, obsoleteResult)
			r.mustHaveRows(t, 0, 0)
			if disk := r.onDisk(t); len(disk) != 0 {
				t.Fatal("files", len(disk))
			}
		})

		t.Run(name+"/deletion commits between export and bind", func(t *testing.T) {
			r := newPreparationDeletionRig(t)
			erase := scope.admit(t, r.analysisRig)
			run := r.admitted(t, "key", "2025-02-01")
			options := r.options(t)
			build := options.Build
			options.Build = func(ctx context.Context, cmd analyticsinput.Command, ledger, manifest io.Writer) (
				analyticsinput.Result, error,
			) {
				result, err := build(ctx, cmd, ledger, manifest)
				if got := <-start(erase); got.err != nil {
					t.Error(got.err)
				}
				return result, err
			}

			r.mustEnd(t, assemble(t, options), run.ID, obsoleteResult)
			r.mustHaveRows(t, 0, 0)
			if disk := r.onDisk(t); len(disk) != 0 {
				t.Fatal("files", len(disk))
			}
		})

		t.Run(name+"/bind waits for the deletion", func(t *testing.T) {
			r := newPreparationDeletionRig(t)
			erase := scope.admit(t, r.analysisRig)
			run := r.admitted(t, "key", "2025-02-01")
			options := r.options(t)
			built, resume := make(chan struct{}), make(chan struct{})
			build := options.Build
			options.Build = func(ctx context.Context, cmd analyticsinput.Command, ledger, manifest io.Writer) (
				analyticsinput.Result, error,
			) {
				result, err := build(ctx, cmd, ledger, manifest)
				close(built)
				<-resume
				return result, err
			}
			holder, release := r.pauseAfterInsert(t, scope.pauseOn)
			running := r.startPreparation(assemble(t, options), run.ID)
			<-built
			deletion := start(erase)
			r.mustQueue(t, holder, 1)
			close(resume)
			r.mustQueue(t, holder, 2)
			release()

			r.mustHaveCounted(t, <-deletion)
			if got := <-running; got.err != nil || got.result.State != contract.Obsolete {
				t.Fatalf("bind after the deletion: %+v %v", got.result, got.err)
			}
			r.mustHaveRows(t, 0, 0)
			if disk := r.onDisk(t); len(disk) != 0 {
				t.Fatal("files", len(disk))
			}
		})

		// Until deletion removes bindings and files (unit U4), a binding committed first stays and the deletion
		// keeps waiting.
		t.Run(name+"/deletion waits for the bind", func(t *testing.T) {
			r := newPreparationDeletionRig(t)
			erase := scope.admit(t, r.analysisRig)
			run := r.admitted(t, "key", "2025-02-01")
			holder, release := r.pauseAfterInsert(t, "trading_analysis_input_bindings")
			running := r.startPreparation(r.composed(t, 0), run.ID)
			r.mustQueue(t, holder, 1)
			deletion := start(erase)
			r.mustQueue(t, holder, 2)
			release()

			got := <-running
			r.mustHaveCounted(t, <-deletion)
			r.mustHaveRows(t, 2, 1)
			// The deletion may or may not have marked anything yet, so the bound result is the only outcome.
			mustBeBound(t, got)
			r.mustEnd(t, r.composed(t, 0), run.ID, obsoleteResult)
		})
	}
}

// Until unit U4 a deletion cannot prove the files of a bound Run gone, so it holds instead of completing.
func TestAnalysisDeletionHoldsABoundRun(t *testing.T) {
	for name, scope := range runScopes() {
		t.Run(name, func(t *testing.T) {
			runs := newRunRig(t, scope.otherAccount)
			r := preparationOn(t, runs.analysisRig)
			capability := r.composed(t, 0)
			bound := r.mustBind(t, capability, runs.runs["second"].ID)
			scope.admit(t, runs)
			before := runs.analysisRows(t)
			step := scope.tick(runs, t)
			for range 6 {
				if err := step(r.ctx, time.Second); err != nil {
					t.Fatal("tick:", err)
				}
			}

			var state string
			if err := r.pool.QueryRow(r.ctx, `SELECT state FROM trading_deletion_requests WHERE id=$1`, scope.request).
				Scan(&state); err != nil || state != "CANCELLING_JOBS" {
				t.Fatal("state", state, err)
			}
			if after := runs.analysisRows(t); after != before {
				t.Fatalf("Analysis rows changed:\n%s\n%s", before, after)
			}
			r.mustHaveRows(t, 2, 1)
			r.mustHoldPair(t, bound)
			if !slices.Contains(scope.removed, "second") {
				t.Fatal("fixture no longer deletes the bound Run")
			}
		})
	}
}

// AIW-A08: an inactive parent is not a failure of the Run, and a raw-only deletion blocks nothing.
func TestAnalysisPreparationFollowsTheParentState(t *testing.T) {
	r := newPreparationRig(t)
	run := r.admitted(t, "key", "2025-02-01")
	capability := r.composed(t, 0)

	r.exec(t, `UPDATE trading_import_sessions SET deletion_pending=TRUE WHERE id=$1`, r.session)
	r.mustEnd(t, capability, run.ID, obsoleteResult)
	// A deletion of the original files alone raises the Session generation and leaves the Revision usable.
	r.exec(t, `UPDATE trading_import_sessions SET deletion_pending=FALSE,deletion_generation=deletion_generation+1
WHERE id=$1`, r.session)
	r.mustBind(t, capability, run.ID)
}
