package bootstrap

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/logging"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

func runtimeConfig(t *testing.T, role string) config.Config {
	t.Helper()
	db := postgres.Open(t)
	lookup := func(key string) (string, bool) {
		if key == "TRADING_REVIEW_DATABASE_URL" {
			return db.Pool.Config().ConnString(), true
		}

		return "", false
	}
	cfg, err := config.Load(role, lookup)
	if err != nil {
		t.Fatal(err)
	}

	return cfg
}

func TestAPIUsesRealDatabaseTransactionAndClosesPoolAfterShutdown(t *testing.T) {
	cfg := runtimeConfig(t, config.API)
	var logs bytes.Buffer
	r, err := open(context.Background(), cfg, logging.New(&logs, slog.LevelInfo, cfg.Role))
	if err != nil {
		t.Fatal(err)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		r.pool.Close()
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		defer close(done)

		done <- r.serve(ctx, listener)
	}()
	t.Cleanup(func() {
		cancel()

		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("runtime did not stop")
		}
	})
	client := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}, Timeout: 3 * time.Second}
	base := "http://" + listener.Addr().String()

	for _, path := range []string{"/livez", "/readyz"} {
		response, err := client.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}

		body, _ := io.ReadAll(io.LimitReader(response.Body, 1024))
		response.Body.Close()
		if response.StatusCode != http.StatusOK || !strings.Contains(string(body), "ok") {
			t.Fatalf("runtime probe failed: %s %d", path, response.StatusCode)
		}
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	if r.pool.Stat().TotalConns() != 0 || !r.draining.Load() {
		t.Fatal("runtime returned before resource closure")
	}

	if !strings.Contains(logs.String(), "draining") || strings.Contains(logs.String(), cfg.DatabaseURL) {
		t.Fatal("missing lifecycle evidence or unsafe logs")
	}
}

func TestReadinessFailsAfterDatabaseClosureWithoutDetails(t *testing.T) {
	cfg := runtimeConfig(t, config.API)
	r, err := open(context.Background(), cfg, logging.New(io.Discard, slog.LevelInfo, cfg.Role))
	if err != nil {
		t.Fatal(err)
	}

	r.pool.Close()
	response := httptest.NewRecorder()
	r.handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusServiceUnavailable ||
		strings.Contains(response.Body.String(), "database") ||
		strings.Contains(response.Body.String(), "postgres") {
		t.Fatal("dependency readiness/details incorrect")
	}
}

func TestWorkerIsLiveButNotReadyWithoutRegisteredJobs(t *testing.T) {
	cfg := runtimeConfig(t, config.Worker)
	r, err := open(context.Background(), cfg, logging.New(io.Discard, slog.LevelInfo, cfg.Role))
	if err != nil {
		t.Fatal(err)
	}
	defer r.pool.Close()

	for _, entry := range []struct {
		path   string
		status int
	}{{"/livez", http.StatusOK}, {"/readyz", http.StatusServiceUnavailable}} {
		response := httptest.NewRecorder()
		r.handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, entry.path, nil))
		if response.Code != entry.status {
			t.Fatal("worker claimed readiness without jobs")
		}
	}
}

func TestStartupErrorDoesNotLogCredentialConfiguration(t *testing.T) {
	const secret = "private-credential-marker"
	var logs bytes.Buffer
	lookup := func(key string) (string, bool) {
		if key == "TRADING_REVIEW_DATABASE_URL" {
			return "postgres://name:" + secret + "@[invalid", true
		}

		return "", false
	}
	if code := Main(context.Background(), config.API, lookup, &logs); code != 1 {
		t.Fatal("invalid database configuration started")
	}

	if strings.Contains(logs.String(), secret) || strings.Contains(logs.String(), "postgres://") {
		t.Fatal("startup logging exposed credentials")
	}
}
