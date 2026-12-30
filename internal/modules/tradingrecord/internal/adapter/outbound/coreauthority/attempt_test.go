package coreauthority

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

// observedClient collects what the client reports. Check reports on the goroutine of its caller.
func observedClient(t *testing.T, o Options) (*Client, *[]owneradmission.AuthorityFailure) {
	t.Helper()
	failures := new([]owneradmission.AuthorityFailure)
	o.ObserveFailure = func(failure owneradmission.AuthorityFailure) { *failures = append(*failures, failure) }
	client, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return client, failures
}

func requireFailure(t *testing.T, failures []owneradmission.AuthorityFailure, stage owneradmission.AuthorityStage, osError uint64, status int) {
	t.Helper()
	if len(failures) != 1 {
		t.Fatalf("failures = %+v, want one", failures)
	}
	got := failures[0]
	if got.Stage != stage || got.OSErrorCode != osError || got.HTTPStatus != status || got.Elapsed < 0 {
		t.Fatalf("failure = %+v, want stage=%s os=%d status=%d", got, stage, osError, status)
	}
}

func authorityServer(t *testing.T, http2 bool, answer http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewUnstartedServer(answer)
	server.EnableHTTP2 = http2
	server.StartTLS()
	t.Cleanup(server.Close)
	return server
}

func answerCheck(t *testing.T, w http.ResponseWriter, r *http.Request, change func(map[string]any)) {
	var request map[string]string
	if json.NewDecoder(r.Body).Decode(&request) != nil {
		t.Error("test request unavailable")
		return
	}
	body := reply(expected(), request["checkId"])
	change(body)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(body)
}

// hang reads the body first, because an HTTP/1.1 server notices the end of its client only after that.
func hang(_ http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	<-r.Context().Done()
}

func TestFailureBeforeSendingIsPrepare(t *testing.T) {
	for name, change := range map[string]func(*Options){
		"credential error":  func(o *Options) { o.Credential = func(context.Context) (string, error) { return "", syscall.Errno(5) } },
		"reused credential": func(o *Options) { o.ForbiddenCredentials = []string{outboundCredential} },
	} {
		t.Run(name, func(t *testing.T) {
			o := unusedOptions()
			change(&o)
			client, failures := observedClient(t, o)

			if _, err := client.Check(t.Context(), expected()); !errors.Is(err, owneradmission.ErrAuthorityUnavailable) {
				t.Fatal(err)
			}
			requireFailure(t, *failures, owneradmission.AuthorityPrepare, 0, 0)
		})
	}

	t.Run("closed client", func(t *testing.T) {
		client, failures := observedClient(t, unusedOptions())
		client.Close()

		if _, err := client.Check(t.Context(), expected()); !errors.Is(err, owneradmission.ErrAuthorityUnavailable) {
			t.Fatal(err)
		}
		requireFailure(t, *failures, owneradmission.AuthorityPrepare, 0, 0)
	})
}

func unusedOptions() Options {
	return Options{
		Endpoint: "https://authority.invalid" + Path, Timeout: 5 * time.Second, MaxConnections: 1,
		Credential: func(context.Context) (string, error) { return outboundCredential, nil },
	}
}

// The dial is replaced, so these cases open no socket.
func TestFailureToConnectKeepsOnlyTheOSNumber(t *testing.T) {
	for name, test := range map[string]struct {
		dial func(context.Context) error
		want uint64
	}{
		"system error": {func(context.Context) error {
			return &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connectex", syscall.Errno(10014))}
		}, 10014},
		"name lookup": {func(context.Context) error {
			return &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "authority.invalid"}}
		}, 0},
		"timeout": {func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, 0},
	} {
		t.Run(name, func(t *testing.T) {
			o := unusedOptions()
			o.Timeout = 50 * time.Millisecond
			client, failures := observedClient(t, o)
			client.transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) { return nil, test.dial(ctx) }

			if _, err := client.Check(t.Context(), expected()); !errors.Is(err, owneradmission.ErrAuthorityUnavailable) {
				t.Fatal(err)
			}
			requireFailure(t, *failures, owneradmission.AuthorityConnect, test.want, 0)
			if name == "timeout" && (*failures)[0].Elapsed < o.Timeout {
				t.Fatalf("elapsed %s, before the timeout %s", (*failures)[0].Elapsed, o.Timeout)
			}
		})
	}
}

func TestFailureOfTheHandshakeIsTLS(t *testing.T) {
	t.Run("unknown certificate", func(t *testing.T) {
		o := optionsFor(authorityServer(t, false, hang))
		o.RootCAs = x509.NewCertPool()
		client, failures := observedClient(t, o)

		if _, err := client.Check(t.Context(), expected()); !errors.Is(err, owneradmission.ErrAuthorityUnavailable) {
			t.Fatal(err)
		}
		requireFailure(t, *failures, owneradmission.AuthorityTLS, 0, 0)
	})

	t.Run("silent peer", func(t *testing.T) {
		o := unusedOptions()
		o.Timeout = 50 * time.Millisecond
		client, failures := observedClient(t, o)
		client.transport.DialContext = func(context.Context, string, string) (net.Conn, error) {
			near, far := net.Pipe()
			t.Cleanup(func() { far.Close() })
			return near, nil
		}

		if _, err := client.Check(t.Context(), expected()); !errors.Is(err, owneradmission.ErrAuthorityUnavailable) {
			t.Fatal(err)
		}
		requireFailure(t, *failures, owneradmission.AuthorityTLS, 0, 0)
	})
}

func TestFailureOfTheReply(t *testing.T) {
	for name, test := range map[string]struct {
		answer http.HandlerFunc
		stage  owneradmission.AuthorityStage
		status int
	}{
		"no reply": {hang, owneradmission.AuthorityResponse, 0},
		"cut body": {func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Length", "1024")
			w.Write([]byte("{"))
		}, owneradmission.AuthorityResponse, 200},
		"refused": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(403) }, owneradmission.AuthorityStatus, 403},
		"error":   {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }, owneradmission.AuthorityStatus, 503},
		"media": {func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
		}, owneradmission.AuthorityFormat, 200},
		"too long": {func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.(http.Flusher).Flush() // without a Content-Length
			w.Write([]byte(strings.Repeat(" ", 4097)))
		}, owneradmission.AuthorityFormat, 200},
		"another Member": {func(w http.ResponseWriter, r *http.Request) {
			answerCheck(t, w, r, func(body map[string]any) { body["sub"] = "2" })
		}, owneradmission.AuthorityFormat, 200},
	} {
		for _, protocol := range []string{"HTTP/1.1", "HTTP/2"} {
			t.Run(name+"/"+protocol, func(t *testing.T) {
				o := optionsFor(authorityServer(t, protocol == "HTTP/2", test.answer))
				if name == "no reply" {
					o.Timeout = 500 * time.Millisecond
				}
				client, failures := observedClient(t, o)

				if _, err := client.Check(t.Context(), expected()); !errors.Is(err, owneradmission.ErrAuthorityUnavailable) {
					t.Fatal(err)
				}
				requireFailure(t, *failures, test.stage, 0, test.status)
			})
		}
	}
}

// A reused connection skips the dial and the handshake.
func TestFailureOnAReusedConnectionIsResponse(t *testing.T) {
	for _, protocol := range []string{"HTTP/1.1", "HTTP/2"} {
		t.Run(protocol, func(t *testing.T) {
			var calls atomic.Int32
			server := authorityServer(t, protocol == "HTTP/2", func(w http.ResponseWriter, r *http.Request) {
				if r.Proto[:6] != protocol[:6] {
					t.Error("protocol", r.Proto)
				}
				if calls.Add(1) > 1 {
					hang(w, r)
					return
				}
				answerCheck(t, w, r, func(map[string]any) {})
			})
			o := optionsFor(server)
			o.Timeout = 500 * time.Millisecond
			client, failures := observedClient(t, o)

			if _, err := client.Check(t.Context(), expected()); err != nil || len(*failures) != 0 {
				t.Fatalf("err=%v failures=%+v", err, *failures)
			}
			if _, err := client.Check(t.Context(), expected()); !errors.Is(err, owneradmission.ErrAuthorityUnavailable) {
				t.Fatal(err)
			}
			requireFailure(t, *failures, owneradmission.AuthorityResponse, 0, 0)
		})
	}
}

func TestRequestDeadlineDuringTheCheckIsReported(t *testing.T) {
	client, failures := observedClient(t, optionsFor(authorityServer(t, false, hang)))
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()

	if _, err := client.Check(ctx, expected()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	requireFailure(t, *failures, owneradmission.AuthorityResponse, 0, 0)
}

func TestDenialAndCancellationAreNotReported(t *testing.T) {
	t.Run("denied Member", func(t *testing.T) {
		client, failures := observedClient(t, optionsFor(authorityServer(t, false, func(w http.ResponseWriter, r *http.Request) {
			answerCheck(t, w, r, func(body map[string]any) {
				for _, field := range []string{"sub", "actor", "iss", "aud", "scope", "jti", "exp", "policyRevision"} {
					delete(body, field)
				}
				body["active"] = false
			})
		})))

		if _, err := client.Check(t.Context(), expected()); !errors.Is(err, owneradmission.ErrMemberDenied) || len(*failures) != 0 {
			t.Fatalf("err=%v failures=%+v", err, *failures)
		}
	})

	t.Run("canceled during the check", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		o := optionsFor(authorityServer(t, false, func(w http.ResponseWriter, r *http.Request) {
			cancel()
			hang(w, r)
		}))
		client, failures := observedClient(t, o)

		if _, err := client.Check(ctx, expected()); !errors.Is(err, context.Canceled) || len(*failures) != 0 {
			t.Fatalf("err=%v failures=%+v", err, *failures)
		}
	})

	t.Run("over before the check", func(t *testing.T) {
		client, failures := observedClient(t, unusedOptions())
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		expired, cancelExpired := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		defer cancelExpired()

		for _, ctx := range []context.Context{canceled, expired} {
			if _, err := client.Check(ctx, expected()); err != ctx.Err() || len(*failures) != 0 {
				t.Fatalf("err=%v failures=%+v", err, *failures)
			}
		}
	})
}
