package telemetry_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/trace"

	"github.com/den-agent/harness/telemetry"
	"github.com/den-agent/harness/telemetry/telemetrytest"
)

// A request through Transport reaches a server behind Handler as one
// trace, and neither span holds the URL's query.
func TestHTTPCarriesTheTrace(t *testing.T) {
	rec := telemetrytest.Record(t)
	var seen trace.SpanContext
	hs := httptest.NewServer(telemetry.Handler("GET /bundle", http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = trace.SpanContextFromContext(r.Context())
	})))
	defer hs.Close()

	ctx, root := telemetry.Start(t.Context(), "root")
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, hs.URL+"/bundle?X-Amz-Signature=secret", http.NoBody)
	resp, err := (&http.Client{Transport: telemetry.Transport(nil)}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	root.End()

	client := telemetrytest.Find(t, rec, "GET "+strings.TrimPrefix(hs.URL, "http://"))
	server := telemetrytest.Find(t, rec, "GET /bundle")
	telemetrytest.ChildOf(t, client, root.SpanContext())
	telemetrytest.ChildOf(t, server, client.SpanContext())
	if seen.SpanID() != server.SpanContext().SpanID() {
		t.Errorf("handler's span %s, want the server span %s", seen.SpanID(), server.SpanContext().SpanID())
	}
	for _, s := range rec.Ended() {
		for _, a := range s.Attributes() {
			if strings.Contains(a.Value.String(), "secret") {
				t.Errorf("span %q holds the query in %s", s.Name(), a.Key)
			}
		}
	}
}

// A log line written with a span's context names the span.
func TestLogHandler(t *testing.T) {
	telemetrytest.Record(t)
	var buf bytes.Buffer
	log := slog.New(telemetry.LogHandler(slog.NewJSONHandler(&buf, nil))).With("conversation", "c")
	ctx, span := telemetry.Start(t.Context(), "turn")
	log.InfoContext(ctx, "turn")
	span.End()
	log.InfoContext(context.Background(), "agent")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if want := `"trace_id":"` + span.SpanContext().TraceID().String() + `","span_id":"` + span.SpanContext().SpanID().String() + `"`; !strings.Contains(lines[0], want) {
		t.Errorf("line %s, want %s", lines[0], want)
	}
	if strings.Contains(lines[1], "trace_id") {
		t.Errorf("a line without a span: %s", lines[1])
	}
}

// Inject carries a span's context in a map; without a span there is none.
func TestInject(t *testing.T) {
	telemetrytest.Record(t)
	if got := telemetry.Inject(t.Context()); got != nil {
		t.Errorf("no span: %v", got)
	}
	ctx, span := telemetry.Start(t.Context(), "call")
	defer span.End()
	if got := telemetry.Inject(ctx)["traceparent"]; !strings.Contains(got, span.SpanContext().SpanID().String()) {
		t.Errorf("traceparent %q", got)
	}
}
