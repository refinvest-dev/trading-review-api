package tracecontext_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
	"go.opentelemetry.io/otel/trace"
)

const parent = "00-12345678901234567890123456789012-1234567890123456-01"

func TestValidatedParentStateAndFreshOutboundSpan(t *testing.T) {
	headers := http.Header{"Traceparent": []string{parent}, "Tracestate": []string{"one=value", "two=other"}, "Baggage": []string{"token=secret"}}
	ctx, err := tracecontext.FromHeaders(context.Background(), headers)
	if err != nil || tracecontext.ID(ctx) != "12345678901234567890123456789012" {
		t.Fatal("valid W3C context rejected")
	}
	local := trace.SpanContextFromContext(ctx)
	if local.IsRemote() || local.SpanID().String() == "1234567890123456" || local.TraceState().String() != "one=value,two=other" {
		t.Fatal("local span/state was not derived safely")
	}
	out := http.Header{"baggage": []string{"token=secret"}, "Traceparent": []string{"stale"}}
	if tracecontext.Inject(ctx, out) != nil || out.Get("Traceparent") == parent || strings.Contains(out.Get("Traceparent"), local.SpanID().String()) ||
		out.Get("Tracestate") != "one=value,two=other" || out["baggage"] != nil || out.Get("Baggage") != "" {
		t.Fatal("outbound span reused parent or propagated baggage")
	}
}

func TestMalformedAndAmbiguousParentsStartFreshTrace(t *testing.T) {
	for name, parents := range map[string][]string{
		"absent": nil, "empty": {""}, "duplicate": {parent, parent},
		"zero":        {"00-00000000000000000000000000000000-1234567890123456-01"},
		"uppercase":   {"00-ABCDEF12345678901234567890123456-1234567890123456-01"},
		"unsupported": {"ff-12345678901234567890123456789012-1234567890123456-01"},
		"oversize":    {strings.Repeat("a", 513)},
	} {
		t.Run(name, func(t *testing.T) {
			headers := http.Header{"Traceparent": parents, "Tracestate": []string{"one=value"}}
			ctx, err := tracecontext.FromHeaders(context.Background(), headers)
			sc := trace.SpanContextFromContext(ctx)
			if err != nil || !sc.IsValid() || tracecontext.ID(ctx) == "12345678901234567890123456789012" || sc.TraceState().Len() != 0 {
				t.Fatal("malformed parent/state survived")
			}
		})
	}
}

func TestUnvalidatedContextAndCaseAmbiguityAreNotInboundProof(t *testing.T) {
	trusted, err := tracecontext.FromHeaders(context.Background(), http.Header{"Traceparent": []string{parent}})
	if err != nil {
		t.Fatal(err)
	}
	for _, headers := range []http.Header{
		{},
		{"Traceparent": []string{parent}, "traceparent": []string{parent}},
	} {
		ctx, err := tracecontext.FromHeaders(trusted, headers)
		if err != nil || tracecontext.ID(ctx) == tracecontext.ID(trusted) {
			t.Fatal("preexisting Context or ambiguous header became a parent")
		}
	}
}

func TestInvalidOrUnboundedStateIsDropped(t *testing.T) {
	for _, state := range []string{"bad key=value", "one=a,one=b", strings.Repeat("a", 513), strings.Repeat("a=v,", 32) + "b=v"} {
		ctx, err := tracecontext.FromHeaders(context.Background(), http.Header{"Traceparent": []string{parent}, "Tracestate": []string{state}})
		if err != nil || tracecontext.ID(ctx) != "12345678901234567890123456789012" || trace.SpanContextFromContext(ctx).TraceState().Len() != 0 {
			t.Fatal("invalid state survived validation")
		}
	}
}

func TestCancellationAndNoImplicitOutboundTrace(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := tracecontext.FromHeaders(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost")
	}
	out := http.Header{"Traceparent": []string{parent}, "Tracestate": []string{"one=value"}}
	if tracecontext.Inject(context.Background(), out) != nil || len(out) != 0 || tracecontext.ID(context.Background()) != "" {
		t.Fatal("implicit outbound trace inherited raw headers")
	}
}
