// Package tracecontext owns bounded W3C wire context, without a global tracer or authentication state.
package tracecontext

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"strings"

	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

var ErrContext = errors.New("trace context unavailable")

// FromHeaders starts a local child only from validated inbound headers, preserving cancellation.
func FromHeaders(ctx context.Context, headers http.Header) (context.Context, error) {
	if ctx == nil {
		return nil, ErrContext
	}
	carrier := propagation.MapCarrier{}
	if parents, ok := values(headers, "traceparent", 512); ok && len(parents) == 1 {
		carrier["traceparent"] = parents[0]
		if state, ok := valuesForState(headers); ok {
			carrier["tracestate"] = state
		}
	}
	base := trace.ContextWithSpanContext(ctx, trace.SpanContext{})
	remote := (propagation.TraceContext{}).Extract(base, carrier)
	return child(ctx, trace.SpanContextFromContext(remote))
}

// Inject adds a fresh outbound span under the validated current trace. It never copies baggage.
func Inject(ctx context.Context, headers http.Header) error {
	if ctx == nil || headers == nil {
		return ErrContext
	}
	for key := range headers {
		if strings.EqualFold(key, "traceparent") || strings.EqualFold(key, "tracestate") || strings.EqualFold(key, "baggage") {
			delete(headers, key)
		}
	}
	parent := trace.SpanContextFromContext(ctx)
	if !parent.IsValid() {
		return nil
	}
	outbound, err := child(ctx, parent)
	if err != nil {
		return err
	}
	(propagation.TraceContext{}).Inject(outbound, propagation.HeaderCarrier(headers))
	return nil
}

func ID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	span := trace.SpanContextFromContext(ctx)
	if !span.IsValid() {
		return ""
	}
	return span.TraceID().String()
}

func child(ctx context.Context, parent trace.SpanContext) (context.Context, error) {
	id := parent.TraceID()
	if !id.IsValid() {
		if _, err := rand.Read(id[:]); err != nil || !id.IsValid() {
			return nil, ErrContext
		}
	}
	var span trace.SpanID
	if _, err := rand.Read(span[:]); err != nil || !span.IsValid() {
		return nil, ErrContext
	}
	prepared := trace.ContextWithSpanContext(ctx, trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: id, SpanID: span, TraceFlags: parent.TraceFlags(), TraceState: parent.TraceState(),
	}))
	return prepared, ctx.Err()
}

func values(headers http.Header, name string, limit int) ([]string, bool) {
	var result []string
	keys, size := 0, 0
	for key, entries := range headers {
		if !strings.EqualFold(key, name) {
			continue
		}
		keys++
		for _, entry := range entries {
			size += len(entry)
			if size > limit || len(result) >= 32 {
				return nil, false
			}
			result = append(result, entry)
		}
	}
	return result, keys == 1 && len(result) > 0
}

func valuesForState(headers http.Header) (string, bool) {
	entries, ok := values(headers, "tracestate", 512)
	if !ok {
		return "", false
	}
	joined := strings.Join(entries, ",")
	if len(joined) > 512 {
		return "", false
	}
	state, err := trace.ParseTraceState(joined)
	return state.String(), err == nil
}
