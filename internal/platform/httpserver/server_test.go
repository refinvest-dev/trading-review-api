package httpserver

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"
)

type result struct{ err error }

func testServer(t *testing.T, handler http.Handler, grace, join time.Duration) (context.CancelFunc, <-chan struct{}, <-chan result, string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	draining := make(chan struct{})
	done := make(chan result, 1)
	go func() {
		defer close(done)

		done <- result{
			Serve(
				ctx,
				listener,
				handler,
				Options{
					ReadHeaderTimeout: time.Second,
					WriteTimeout:      time.Second,
					IdleTimeout:       time.Second,
					DrainTimeout:      grace,
					ForceJoinTimeout:  join,
					OnDrain:           func() { close(draining) },
					ErrorLog:          log.New(io.Discard, "", 0),
				},
			),
		}
	}()
	t.Cleanup(func() {
		cancel()

		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("server did not join")
		}
	})
	return cancel, draining, done, "http://" + listener.Addr().String()
}

func request(url string) <-chan error {
	done := make(chan error, 1)
	go func() {
		client := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}, Timeout: 3 * time.Second}
		response, err := client.Get(url)
		if err == nil {
			_, _ = io.Copy(io.Discard, response.Body)
			err = response.Body.Close()
		}

		done <- err
		close(done)
	}()
	return done
}

func await(t *testing.T, ch <-chan struct{}) {
	t.Helper()

	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatal("lifecycle checkpoint timed out")
	}
}

func TestDrainWaitsForAcceptedHandlerBeforeReturning(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	cancel, draining, done, url := testServer(
		t,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(entered)
			<-release
			w.WriteHeader(http.StatusOK)
		}),
		time.Second,
		time.Second,
	)
	client := request(url)
	await(t, entered)
	cancel()
	await(t, draining)

	select {
	case <-done:
		t.Fatal("server returned with active handler")
	default:
	}

	once.Do(func() { close(release) })
	if result := <-done; result.err != nil {
		t.Fatal(result.err)
	}

	if err := <-client; err != nil {
		t.Fatal(err)
	}
}

func TestDrainDeadlineCancelsAndJoinsCooperativeHandler(t *testing.T) {
	entered := make(chan struct{})
	exited := make(chan struct{})
	cancel, _, done, url := testServer(
		t,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(entered)
			<-r.Context().Done()
			close(exited)
		}),
		30*time.Millisecond,
		time.Second,
	)
	client := request(url)
	await(t, entered)
	cancel()
	result := <-done
	if !errors.Is(result.err, ErrDrain) || errors.Is(result.err, ErrUndrained) {
		t.Fatalf("wrong forced drain result: %v", result.err)
	}

	await(t, exited)
	<-client
}

func TestUncooperativeHandlerIsReportedWithoutPretendingJoined(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	exited := make(chan struct{})
	var once sync.Once
	t.Cleanup(func() {
		once.Do(func() { close(release) })

		select {
		case <-entered:
			await(t, exited)
		default:
		}
	})
	cancel, _, done, url := testServer(
		t,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(entered)
			<-release
			close(exited)
		}),
		20*time.Millisecond,
		30*time.Millisecond,
	)
	client := request(url)
	await(t, entered)
	cancel()
	if result := <-done; !errors.Is(result.err, ErrUndrained) {
		t.Fatalf("unjoined handler hidden: %v", result.err)
	}

	once.Do(func() { close(release) })
	await(t, exited)
	<-client
}
