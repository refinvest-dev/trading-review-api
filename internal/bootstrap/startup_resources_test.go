package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/logging"
)

// fixturePools is what postgres.Open keeps open until the test ends.
const fixturePools = 3

func quietLogger() *slog.Logger { return logging.New(io.Discard, slog.LevelInfo, "test") }

// openPools counts the database pools of this process that are not closed. A failed open returns no runtime,
// so its pool cannot be asked. Each open pool runs one health check.
func openPools(t *testing.T) int {
	t.Helper()
	stacks := make([]byte, 1<<20)
	for {
		if n := goruntime.Stack(stacks, true); n < len(stacks) {
			return strings.Count(string(stacks[:n]), "pgxpool.(*Pool).backgroundHealthCheck(")
		}
		stacks = make([]byte, 2*len(stacks))
	}
}

// settledPools waits until want pools are open, because a pool starts and ends its health check on its own.
func settledPools(t *testing.T, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for openPools(t) != want {
		if time.Now().After(deadline) {
			t.Fatalf("%d database pools are open, want %d", openPools(t), want)
		}
		time.Sleep(time.Millisecond)
	}
}

// folderInUse reports whether this process still holds the folder open.
func folderInUse(t *testing.T, folder string) bool {
	t.Helper()
	switch goruntime.GOOS {
	case "windows": // An open folder cannot be renamed.
		moved := folder + ".moved"
		if os.Rename(folder, moved) != nil {
			return true
		}
		if err := os.Rename(moved, folder); err != nil {
			t.Fatal(err)
		}
		return false
	case "linux":
		folder, err := filepath.EvalSymlinks(folder)
		if err != nil {
			t.Fatal(err)
		}
		open, err := filepath.Glob("/proc/self/fd/*")
		if err != nil || len(open) == 0 {
			t.Fatal("open files unavailable", err)
		}
		return slices.ContainsFunc(open, func(file string) bool {
			target, _ := os.Readlink(file)
			return target == folder || strings.HasPrefix(target, folder+"/")
		})
	}
	t.Skip("open folders are not visible on this system")
	return false
}

// workerModes are valid settings of every Worker mode. The folders and files they name do not exist.
func workerModes(t *testing.T) map[string]map[string]string {
	t.Helper()
	absent := filepath.Join(t.TempDir(), "absent")
	deletion := func(prefix string, legacy bool) map[string]string {
		values := map[string]string{
			"CORE_RAW_ROOT": absent, "GO_RAW_ROOT": absent, "CORE_WORKSPACE_ROOT": absent,
			"STORAGE_ID": workerStorageID, "COMPUTE_ORIGIN": "https://compute.test",
		}
		if legacy {
			values["REVISION_ROOT"], values["ANALYSIS_INPUT_ROOT"], values["CORE_TEMP_ROOTS"] = absent, absent, absent
		}
		settings := map[string]string{}
		for name, value := range values {
			settings["TRADING_REVIEW_"+prefix+"_DELETE_"+name] = value
		}
		return settings
	}

	return map[string]map[string]string{
		"raw-upload-recovery": {
			"TRADING_REVIEW_RAW_RECOVERY_ROOT": absent, "TRADING_REVIEW_RAW_RECOVERY_STORAGE_ID": workerStorageID,
		},
		"book-deletion":           deletion("BOOK", true),
		"account-deletion":        deletion("ACCOUNT", true),
		"import-session-deletion": deletion("IMPORT_SESSION", true),
		"raw-artifact-deletion":   deletion("RAW_ARTIFACT", false),
		"normalization": {
			"TRADING_REVIEW_NORMALIZATION_WORKSPACE_ROOT": absent, "TRADING_REVIEW_NORMALIZATION_RAW_ROOT": absent,
			"TRADING_REVIEW_NORMALIZATION_STORAGE_ID":        workerStorageID,
			"TRADING_REVIEW_NORMALIZATION_KEY_FILE":          absent,
			"TRADING_REVIEW_NORMALIZATION_KEY_VERSION":       "k1",
			"TRADING_REVIEW_NORMALIZATION_GRANT_SECRET_FILE": absent,
			"TRADING_REVIEW_NORMALIZATION_GRANT_BASE_URL":    "https://trading-review.test",
			"TRADING_REVIEW_NORMALIZATION_COMPUTE_ORIGIN":    "https://compute.test",
		},
		"analysis": {
			"TRADING_REVIEW_ANALYSIS_WORKER_INPUT_ROOT": absent, "TRADING_REVIEW_ANALYSIS_WORKER_WORKSPACE_ROOT": absent,
			"TRADING_REVIEW_ANALYSIS_WORKER_KEY_FILE":          absent,
			"TRADING_REVIEW_ANALYSIS_WORKER_KEY_VERSION":       "k1",
			"TRADING_REVIEW_ANALYSIS_WORKER_GRANT_SECRET_FILE": absent,
			"TRADING_REVIEW_ANALYSIS_WORKER_GRANT_BASE_URL":    "https://trading-review.test",
			"TRADING_REVIEW_ANALYSIS_WORKER_COMPUTE_ORIGIN":    "https://compute.test",
			"TRADING_REVIEW_ANALYSIS_WORKER_SNOWFLAKE_NODE":    "1",
		},
	}
}

func TestOpenClosesTheDatabaseWhenAWorkerCannotStart(t *testing.T) {
	databaseURL := runtimeConfig(t, config.Worker).DatabaseURL
	settledPools(t, fixturePools)
	for mode, settings := range workerModes(t) {
		t.Run(mode, func(t *testing.T) {
			values := maps.Clone(settings)
			values["TRADING_REVIEW_DATABASE_URL"], values["TRADING_REVIEW_WORKER_MODE"] = databaseURL, mode
			values["REFINVEST_INTERNAL_API_KEY"] = "local-fixture-key"
			cfg, err := config.Load(config.Worker, workerLookup(values))
			if err != nil {
				t.Fatal(err)
			}

			if r, err := open(testStartup(t), cfg, quietLogger()); r != nil || err == nil {
				t.Fatal("the Worker started without its folders and files", err)
			}
			settledPools(t, fixturePools)
		})
	}
}

// grantRoutes turns both grant routes on. It returns the trust file and the folder each route reads.
func grantRoutes(t *testing.T) (material map[string]any, artifacts, inputs string) {
	t.Helper()
	artifacts, inputs = rawRecoveryRoot(t), t.TempDir()
	secrets := t.TempDir()
	key, secret := filepath.Join(secrets, "key"), filepath.Join(secrets, "secret")
	for _, path := range []string{key, secret} {
		if err := os.WriteFile(path, bytes.Repeat([]byte{7}, uploadKeyBytes), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	material = ownerMaterial(t)
	material["normalizationArtifactGrantsEnabled"], material["analysisInputGrantsEnabled"] = true, true
	material["normalizationArtifactGrantSettings"] = map[string]any{
		"root": artifacts, "storageId": workerStorageID, "keyFile": key, "keyVersion": "k1", "secretFile": secret,
		"baseURL": "https://trading-review.test", "maxConcurrent": 2, "downloadTimeout": "1m",
	}
	material["analysisInputGrantSettings"] = map[string]any{
		"root": inputs, "keyFile": key, "keyVersion": "k1", "secretFile": secret,
		"baseURL": "https://trading-review.test", "maxConcurrent": 2, "downloadTimeout": "1m",
	}
	return material, artifacts, inputs
}

func ownerQueryConfig(t *testing.T, material map[string]any) config.Config {
	t.Helper()
	cfg := runtimeConfig(t, config.API)
	cfg.APIMode, cfg.OwnerQueryFile = config.OwnerQuery, ownerFile(t, material)
	return cfg
}

func TestOpenClosesWhatItOpenedWhenTheOwnerAPICannotStart(t *testing.T) {
	for name, spoil := range map[string]func(material map[string]any, absent string){
		"a permission of an operation that is off": func(material map[string]any, _ string) {
			material["callers"].([]any)[0].(map[string]any)["createAccountAllowed"] = true
		},
		"artifact grants": func(material map[string]any, absent string) {
			material["normalizationArtifactGrantSettings"].(map[string]any)["keyFile"] = absent
		},
		"analysis grants": func(material map[string]any, absent string) {
			material["analysisInputGrantSettings"].(map[string]any)["secretFile"] = absent
		},
	} {
		t.Run(name, func(t *testing.T) {
			material, artifacts, inputs := grantRoutes(t)
			spoil(material, filepath.Join(t.TempDir(), "absent"))
			cfg := ownerQueryConfig(t, material)
			settledPools(t, fixturePools)

			if r, err := open(testStartup(t), cfg, quietLogger()); r != nil || err != errOwnerRuntime {
				t.Fatal("unexpected result", err)
			}
			settledPools(t, fixturePools)
			if folderInUse(t, artifacts) || folderInUse(t, inputs) {
				t.Fatal("a grant folder stayed open")
			}
		})
	}
}

func TestOwnerAPIAdmitsNobodyAndReleasesTheGrantFoldersAfterItCloses(t *testing.T) {
	material, artifacts, inputs := grantRoutes(t)
	r, err := open(testStartup(t), ownerQueryConfig(t, material), quietLogger())
	if err != nil {
		t.Fatal(err)
	}
	account := func() int {
		response := httptest.NewRecorder()
		r.handler.ServeHTTP(response, listRuntimeRequest("/internal/trading-review/v1/accounts/1", "invalid"))
		return response.Code
	}
	open, inUse := account(), folderInUse(t, artifacts) && folderInUse(t, inputs)
	r.closeResources()

	if closed := account(); open != http.StatusUnauthorized || closed != http.StatusServiceUnavailable {
		t.Fatalf("with an invalid delegation: %d while open, %d after", open, closed)
	}
	if !inUse {
		t.Fatal("the grant routes do not hold their folders")
	}
	if folderInUse(t, artifacts) || folderInUse(t, inputs) {
		t.Fatal("a grant folder stayed open")
	}
}

// endingStartup ends when its error is asked for the last time that is left. The database driver may ask too.
type endingStartup struct {
	context.Context
	end  context.CancelFunc
	left atomic.Int64
}

func (c *endingStartup) Err() error {
	if c.left.Add(-1) <= 0 {
		c.end()
	}
	return c.Context.Err()
}

// Wherever the startup ends, open reports that and keeps nothing open.
func TestOpenKeepsNothingWhenTheStartupEnds(t *testing.T) {
	material, artifacts, inputs := grantRoutes(t)
	ownerAPI := ownerQueryConfig(t, material)
	healthOnly := ownerAPI
	healthOnly.APIMode, healthOnly.OwnerQueryFile = config.HealthOnly, ""
	for name, cfg := range map[string]config.Config{"health only": healthOnly, "owner API": ownerAPI} {
		t.Run(name, func(t *testing.T) {
			settledPools(t, fixturePools)
			ended := int64(0)
			for {
				bounded, end := context.WithTimeout(t.Context(), 10*time.Second)
				startup := &endingStartup{Context: bounded, end: end}
				startup.left.Store(ended + 1)
				r, err := open(startup, cfg, quietLogger())
				finished := bounded.Err() == nil
				end()
				if finished {
					if err != nil {
						t.Fatal(err)
					}
					r.closeResources()
					break
				}

				if r != nil || !errors.Is(err, context.Canceled) {
					t.Fatalf("check %d of the startup: %v", ended+1, err)
				}
				settledPools(t, fixturePools)
				if folderInUse(t, artifacts) || folderInUse(t, inputs) {
					t.Fatalf("check %d of the startup left a grant folder open", ended+1)
				}
				if ended++; ended > 100 {
					t.Fatal("the startup never finishes")
				}
			}
			if ended < 2 {
				t.Fatal("the startup was not checked before and after it opened the database")
			}
		})
	}
}

func TestStartupRefusesWhatItCannotBound(t *testing.T) {
	cfg, err := config.Load(config.API, workerLookup(map[string]string{
		"TRADING_REVIEW_DATABASE_URL": "postgres://127.0.0.1:1/refinvest_integration",
	}))
	if err != nil {
		t.Fatal(err)
	}
	invalid := cfg
	invalid.MaxConns = 0
	logger := quietLogger()
	bounded := testStartup(t)
	var none context.Context
	never := func(context.Context, config.Config, *slog.Logger) (*runtime, error) {
		t.Error("the resources were opened")
		return nil, errors.New("unexpected")
	}
	prepare := func(ctx context.Context, cfg config.Config, logger *slog.Logger) (*runtime, error) {
		r, _, err := prepareRuntime(ctx, cfg, logger, never, nil)
		return r, err
	}

	for name, test := range map[string]struct {
		start  func(context.Context, config.Config, *slog.Logger) (*runtime, error)
		ctx    context.Context
		cfg    config.Config
		logger *slog.Logger
		want   string
	}{
		"open without a context":       {open, none, cfg, logger, "startup context and logger required"},
		"open without a logger":        {open, bounded, cfg, nil, "startup context and logger required"},
		"open with invalid settings":   {open, bounded, invalid, logger, "invalid database pool limit"},
		"open without a deadline":      {open, t.Context(), cfg, logger, "startup deadline required"},
		"prepare without a context":    {prepare, none, cfg, logger, "runtime context and logger required"},
		"prepare without a logger":     {prepare, bounded, cfg, nil, "runtime context and logger required"},
		"prepare with invalid setting": {prepare, bounded, invalid, logger, "invalid database pool limit"},
	} {
		t.Run(name, func(t *testing.T) {
			if r, err := test.start(test.ctx, test.cfg, test.logger); r != nil || err == nil || err.Error() != test.want {
				t.Fatal("unexpected result", err)
			}
		})
	}
}

func TestOpenAppliesTheSettingsOfTheDatabaseAndTheOwnerAPI(t *testing.T) {
	cfg := ownerQueryConfig(t, ownerMaterial(t))
	cfg.MaxConns = 3
	r, err := open(testStartup(t), cfg, quietLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer r.closeResources()

	pool := r.pool.Config()
	if pool.MaxConns != 3 || pool.ConnConfig.RuntimeParams["application_name"] != "trading-review-api" {
		t.Fatal("database settings lost", pool.MaxConns)
	}
	if r.maxConnections != 4 || r.tlsConfig == nil || len(r.tlsConfig.Certificates) != 1 {
		t.Fatal("connection limit or certificate lost", r.maxConnections)
	}
}

func TestOpenRefusesARequestThatOutlivesItsResponse(t *testing.T) {
	cfg := ownerQueryConfig(t, ownerMaterial(t))
	cfg.WriteTimeout = 2 * time.Second // as long as a request may take
	if r, err := open(testStartup(t), cfg, quietLogger()); r != nil || err != errOwnerRuntime {
		t.Fatal("unexpected result", err)
	}
}

// The probes need no caller. Everything else reaches the owner API, which knows no such route.
func TestOwnerAPIServesOnlyTheProbesWithoutACaller(t *testing.T) {
	r, err := open(testStartup(t), ownerQueryConfig(t, ownerMaterial(t)), quietLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer r.closeResources()

	for _, test := range []struct {
		method, target string
		status         int
	}{
		{http.MethodGet, "/livez", http.StatusOK},
		{http.MethodHead, "/livez", http.StatusOK},
		{http.MethodGet, "/readyz", http.StatusOK},
		{http.MethodHead, "/readyz", http.StatusOK},
		{http.MethodPost, "/livez", http.StatusNotFound},
		{http.MethodGet, "/livez/", http.StatusNotFound},
		{http.MethodGet, "/%6civez", http.StatusNotFound},
		{http.MethodGet, artifactgrant.RedemptionPath + "token", http.StatusNotFound},
		{http.MethodGet, inputgrant.RedemptionPath + "token", http.StatusNotFound},
	} {
		response := httptest.NewRecorder()
		r.handler.ServeHTTP(response, httptest.NewRequest(test.method, test.target, nil))
		if response.Code != test.status {
			t.Errorf("%s %s = %d, want %d", test.method, test.target, response.Code, test.status)
		}
	}
}

// What uses the database closes before it, and only once.
func TestCloseResourcesClosesTheDatabaseLast(t *testing.T) {
	var log bytes.Buffer
	r, err := open(testStartup(t), runtimeConfig(t, config.API), logging.New(&log, slog.LevelInfo, config.API))
	if err != nil {
		t.Fatal(err)
	}
	pool := r.pool
	var closed []string
	closing := func(name string) func() {
		return func() {
			if pool.Ping(t.Context()) != nil {
				t.Error(name, "closed after the database")
			}
			closed = append(closed, name)
		}
	}
	r.jobs = &jobWorker{closes: []func(){closing("job input"), closing("job")}}
	r.deletion = &deletionLoop{close: closing("deletion")}
	r.rawRecovery = &rawRecoveryWorker{close: func() error {
		closing("raw recovery")()
		return errors.New("private-close-cause")
	}}
	r.ownerClose = closing("owner API")
	r.closeResources()
	r.closeResources()

	if want := []string{"job", "job input", "deletion", "raw recovery", "owner API"}; !slices.Equal(closed, want) {
		t.Fatal("closed", closed)
	}
	if pool.Ping(t.Context()) == nil {
		t.Fatal("the database stayed open")
	}
	if !strings.Contains(log.String(), "raw_recovery_close_failed") || strings.Contains(log.String(), "private-") {
		t.Fatal("unexpected log", log.String())
	}
}

func TestPrepareRuntimeReportsTheFailedStageAndItsCause(t *testing.T) {
	cfg := runtimeConfig(t, config.API)
	cause := errors.New("private-cause")
	unavailable := func(context.Context, config.Config, *slog.Logger) (*runtime, error) { return nil, cause }
	refused := func(context.Context, string, string) (net.Listener, error) { return nil, cause }
	settledPools(t, fixturePools)
	for _, test := range []struct {
		stage string
		open  func(context.Context, config.Config, *slog.Logger) (*runtime, error)
		want  string
	}{
		{"resources", unavailable, "private-cause"},
		{"listener", open, "runtime listen failed"},
	} {
		t.Run(test.stage, func(t *testing.T) {
			var log bytes.Buffer
			r, listener, err := prepareRuntime(
				t.Context(), cfg, logging.New(&log, slog.LevelInfo, cfg.Role), test.open, refused)
			if r != nil || listener != nil || err == nil || err.Error() != test.want {
				t.Fatal("unexpected result", err)
			}
			if !strings.Contains(log.String(), `"stage":"`+test.stage+`"`) || strings.Contains(log.String(), "private-") {
				t.Fatal("unexpected log", log.String())
			}
			settledPools(t, fixturePools)
		})
	}
}
