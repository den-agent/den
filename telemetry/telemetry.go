// Package telemetry traces den with OpenTelemetry. A turn is one trace, or
// part of the caller's when its request carries a traceparent: a span for
// the turn, each model call, each tool call, each call to the caller's
// tools, each skill fetched or uploaded, each workspace restored or saved,
// and each HTTP request den sends.
//
// Spans hold names, ids, sizes, counts and outcomes. They never hold what
// the model reads or writes, a tool's input or output, a key, or a URL's
// query, which is where a presigned URL keeps its signature.
//
// The package uses only the OpenTelemetry API, so a library that imports
// it starts no exporter: spans go to the global tracer provider, which the
// agent command sets up and is a no-op otherwise.
package telemetry

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// scope is the instrumentation scope of every span den starts.
const scope = "github.com/den-agent/harness"

// Start starts a span named name, a child of the span in ctx.
func Start(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	return otel.Tracer(scope).Start(ctx, name, trace.WithAttributes(attrs...))
}

// Fail marks span as failed with err, unless err is nil. err's text goes
// into the trace, so it must hold no secret.
func Fail(span trace.Span, err error) {
	if err == nil {
		return
	}
	span.RecordError(err)
	span.SetStatus(codes.Error, err.Error())
}

// End marks span as failed with err, unless err is nil, and ends it.
func End(span trace.Span, err error) {
	Fail(span, err)
	span.End()
}

// Inject returns the trace context of ctx's span, to carry it in a message,
// such as a call event, to the process that continues the trace.
func Inject(ctx context.Context) map[string]string {
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	if len(carrier) == 0 {
		return nil
	}
	return carrier
}

// Extract returns ctx with the span that carrier's trace context names as
// the parent of the spans started from it.
func Extract(ctx context.Context, carrier map[string]string) context.Context {
	return otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier(carrier))
}
