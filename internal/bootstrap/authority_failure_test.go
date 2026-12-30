package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/logging"
)

func TestAuthorityFailureLogHasOnlyFixedFields(t *testing.T) {
	for name, test := range map[string]struct {
		failure owneradmission.AuthorityFailure
		want    string
	}{
		"operating system": {
			owneradmission.AuthorityFailure{Stage: owneradmission.AuthorityConnect, OSErrorCode: 10014, Elapsed: 12 * time.Millisecond},
			`"code":"authority_check_failed","stage":"connect","os_error_code":10014,"elapsed_ms":12}`,
		},
		"status": {
			owneradmission.AuthorityFailure{Stage: owneradmission.AuthorityStatus, HTTPStatus: 503, Elapsed: time.Second},
			`"code":"authority_check_failed","stage":"status","http_status":503,"elapsed_ms":1000}`,
		},
		"neither": {
			owneradmission.AuthorityFailure{Stage: owneradmission.AuthorityTLS},
			`"code":"authority_check_failed","stage":"tls","elapsed_ms":0}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			var log bytes.Buffer
			logAuthorityFailure(logging.New(&log, slog.LevelInfo, config.API), test.failure)

			want := `"level":"WARN","msg":"authority_check","role":"api",` + test.want + "\n"
			if !strings.HasSuffix(log.String(), want) {
				t.Fatalf("log = %s", log.String())
			}
		})
	}
}

// The request ends at the authority, so the pool of this runtime never connects.
func TestOwnerRuntimeLogsAFailedAuthorityCheckWithoutSecrets(t *testing.T) {
	const memberID, account = "9007199254740993", "9223372036854775806"
	f := newListRuntimeFixture(t)
	delegation := f.sign("trading-review:owner:read")

	for name, test := range map[string]struct {
		answer    http.HandlerFunc
		change    func(*httptest.Server, map[string]any)
		cancel    bool
		status    int
		code      string
		stage     string // empty when nothing is logged
		withField string
	}{
		"connect": {
			change: func(server *httptest.Server, _ map[string]any) { server.Close() },
			status: 503, code: "AUTHORITY_UNAVAILABLE", stage: "connect", withField: "os_error_code",
		},
		"tls": {
			change: func(_ *httptest.Server, material map[string]any) {
				material["authorityRootCAs"] = f.material["authorityRootCAs"]
			},
			status: 503, code: "AUTHORITY_UNAVAILABLE", stage: "tls",
		},
		"status": {
			// The reply repeats what the request carried.
			answer: func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Repeated", r.Header.Get("Authorization"))
				w.WriteHeader(500)
				io.Copy(w, r.Body)
			},
			status: 503, code: "AUTHORITY_UNAVAILABLE", stage: "status", withField: "http_status",
		},
		"format": {
			answer: func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Cache-Control", "no-store")
				io.Copy(w, r.Body)
			},
			status: 503, code: "AUTHORITY_UNAVAILABLE", stage: "format", withField: "http_status",
		},
		"canceled": {cancel: true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if test.cancel {
					io.Copy(io.Discard, r.Body) // the server notices the end of its client only after this
					cancel()
					<-r.Context().Done()
					return
				}
				test.answer(w, r)
			}))
			defer server.Close()
			material := make(map[string]any)
			for key, value := range f.material {
				material[key] = value
			}
			material["authorityEndpoint"] = server.URL + "/internal/trading-review/v1/delegations/check"
			material["authorityRootCAs"] = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
			if test.change != nil {
				test.change(server, material)
			}

			var log bytes.Buffer
			handler := authorityOnlyRuntime(t, material, logging.New(&log, slog.LevelDebug, config.API))
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, listRuntimeRequest("/internal/trading-review/v1/accounts/"+account, delegation).WithContext(ctx))

			if test.stage == "" {
				if log.Len() != 0 {
					t.Fatalf("log = %s", log.String())
				}
				return
			}
			if w.Code != test.status || !strings.Contains(w.Body.String(), test.code) {
				t.Fatalf("response = %d %s", w.Code, w.Body)
			}
			var line map[string]any
			if err := json.Unmarshal(log.Bytes(), &line); err != nil {
				t.Fatalf("log is not one line: %s", log.String())
			}
			if line["level"] != "WARN" || line["msg"] != "authority_check" || line["stage"] != test.stage {
				t.Fatalf("log = %s", log.String())
			}
			allowed := map[string]bool{"time": true, "level": true, "msg": true, "role": true, "code": true, "stage": true, "elapsed_ms": true}
			if test.withField != "" {
				allowed[test.withField] = true
				if line[test.withField] == nil {
					t.Fatalf("log without %s: %s", test.withField, log.String())
				}
			}
			for field := range line {
				if !allowed[field] {
					t.Fatalf("unexpected field %s: %s", field, log.String())
				}
			}
			for _, secret := range []string{
				delegation, strings.Split(delegation, ".")[2], strings.Repeat("A", 43), strings.Repeat("B", 43), memberID, account,
				server.Listener.Addr().String(), "https://", "/internal/", "127.0.0.1", "certificate", "refused",
			} {
				if strings.Contains(log.String(), secret) {
					t.Fatalf("log contains %q: %s", secret, log.String())
				}
			}
		})
	}
}

func authorityOnlyRuntime(t *testing.T, material map[string]any, logger *slog.Logger) http.Handler {
	t.Helper()
	raw, err := json.Marshal(material)
	if err != nil {
		t.Fatal(err)
	}
	selection, err := decodeOwnerRuntime(raw, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(t.Context(), "postgres://unused@authority-only.invalid/unused")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	runner, err := newRunner(pool, config.Config{CleanupTimeout: time.Second}, logger, pgx.ReadCommitted)
	if err != nil {
		t.Fatal(err)
	}

	handler, closeOwner, err := newOwnerRuntimeHTTP(testStartup(t), pool, runner, selection, config.ImportPins{}, analysisRuntime{}, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeOwner)
	return handler
}
