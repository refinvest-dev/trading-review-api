package authority

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type cancelRoundTrip func(*http.Request) (*http.Response, error)

func (f cancelRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type cancelReader struct {
	cancel context.CancelFunc
	closed bool
}

func (r *cancelReader) Read([]byte) (int, error) {
	r.cancel()
	return 0, io.EOF
}

func (r *cancelReader) Close() error {
	r.closed = true
	return nil
}

func TestCallerCancellationWinsResponseValidationRace(t *testing.T) {
	for _, stage := range []string{"headers", "body"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			body := &cancelReader{cancel: cancel}
			transport := cancelRoundTrip(func(*http.Request) (*http.Response, error) {
				response := &http.Response{
					StatusCode:    http.StatusOK,
					Header:        make(http.Header),
					Body:          body,
					ContentLength: -1,
				}
				if stage == "headers" {
					cancel()
				} else {
					response.Header.Set("Content-Type", "application/json")
					response.Header.Set("Cache-Control", "no-store")
				}

				return response, nil
			})
			client := &Client{
				endpoint:   "https://synthetic.invalid" + Path,
				http:       &http.Client{Transport: transport, Timeout: time.Second},
				credential: func(context.Context) (string, error) { return strings.Repeat("a", 43), nil },
			}
			expected := Expected{
				Delegation: "synthetic",
				Subject:    "1",
				Actor:      "core",
				Issuer:     "issuer",
				Audience:   Audience,
				Scope:      Scope,
				JTI:        "jti",
				ExpiresAt:  1,
			}
			decision, err := client.Check(ctx, expected)
			if !errors.Is(err, context.Canceled) || decision != (Decision{}) {
				t.Fatal("response-validation race hid caller cancellation")
			}

			if !body.closed {
				t.Fatal("canceled response body was not closed")
			}
		})
	}
}
