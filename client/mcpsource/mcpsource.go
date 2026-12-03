// Package mcpsource gives a turn the tools of an MCP server: it lists
// them over a session the caller opened, and returns them as a
// client.Source whose handlers call the server.
//
//	session, err := mcp.NewClient(&mcp.Implementation{Name: "shop"}, nil).Connect(ctx, transport, nil)
//	tickets, skipped, err := mcpsource.New(ctx, "tickets", session)
//	stream, err := c.Start(ctx, req, tickets)
//
// The caller opens the session, with the user's credentials, and keeps
// it: den and the sandbox never see the server, its URL or its token. One
// session per user and server, reused from turn to turn, lists the tools
// once. Transport builds the transport of a server a plugin names.
//
// A tool den cannot take, such as one whose name agent-tool cannot run,
// is left out and returned in skipped, with why.
package mcpsource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/client"
	"github.com/den-agent/harness/source"
	"github.com/den-agent/harness/telemetry"
)

// Skipped is a server's tool that the source leaves out, and why.
type Skipped struct {
	Tool string
	Why  string
}

// Option sets something about a source New returns.
type Option func(*options)

type options struct {
	gate func(ctx context.Context, t *mcp.Tool, input json.RawMessage) error
}

// Gate runs gate before each call, with the server's tool, whose
// annotations say whether it only reads or may destroy, and the call's
// input. An error stops the call and is what the model reads; gate may
// hold the call for a person and return client.Declined.
func Gate(gate func(ctx context.Context, t *mcp.Tool, input json.RawMessage) error) Option {
	return func(o *options) { o.gate = gate }
}

// New lists the tools of the server session is connected to and returns
// them as a source named name, in the server's order. It fails only if
// the server cannot list its tools.
func New(ctx context.Context, name string, session *mcp.ClientSession, opts ...Option) (*client.Source, []Skipped, error) {
	tools, skipped, err := list(ctx, name, session, opts...)
	if err != nil {
		return nil, nil, err
	}
	return client.NewSource(name, tools...), skipped, nil
}

// list lists the server's tools in den's shape.
func list(ctx context.Context, name string, session *mcp.ClientSession, opts ...Option) (tools []client.Tool, skipped []Skipped, err error) {
	ctx, span := telemetry.Start(ctx, "tools/list "+name, semconv.McpMethodNameToolsList, telemetry.Source.String(name))
	defer func() { telemetry.End(span, err) }()
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	for t, err := range session.Tools(ctx, nil) {
		if err != nil {
			return nil, nil, fmt.Errorf("mcp %s: list the tools: %w", name, err)
		}
		tool, why := convert(t)
		if why != "" {
			skipped = append(skipped, Skipped{Tool: t.Name, Why: why})
			continue
		}
		tool.Run = runner(name, session, t, o.gate)
		tools = append(tools, tool)
	}
	return tools, skipped, nil
}

// maxSummary is the most bytes of a tool's description its line in the
// prompt shows; the rest is in its help.
const maxSummary = 200

// convert turns an MCP tool into den's shape, or says why it cannot.
func convert(t *mcp.Tool) (tool client.Tool, why string) {
	if !source.ValidName(t.Name) {
		return client.Tool{}, "its name is not one agent-tool can run: letters, digits, _, . and -, starting with a letter, at most 64, and not help"
	}
	spec := source.Tool{Name: t.Name}
	desc := strings.TrimSpace(t.Description)
	if desc == "" {
		desc = strings.TrimSpace(t.Title)
	}
	spec.Summary = summary(desc)
	if spec.Summary != desc {
		spec.Description = desc
	}
	in, err := schema(t.InputSchema)
	if err != nil {
		return client.Tool{}, "its input schema: " + err.Error()
	}
	if in == nil {
		in = json.RawMessage(`{"type":"object"}`)
	}
	if _, err = agent.CompileSchema(t.Name, in); err != nil {
		return client.Tool{}, "its input schema: " + err.Error()
	}
	spec.InputSchema = in
	out, err := schema(t.OutputSchema)
	if err == nil && out != nil {
		_, err = agent.CompileSchema(t.Name, out)
	}
	if err != nil {
		return client.Tool{}, "its output schema: " + err.Error()
	}
	spec.OutputSchema = out
	return client.Tool{Spec: spec}, ""
}

// schema returns a tool's schema as JSON, nil for none.
func schema(s any) (json.RawMessage, error) {
	if s == nil {
		return nil, nil
	}
	data, err := json.Marshal(s)
	if err != nil || string(data) == "null" {
		return nil, err
	}
	return data, nil
}

// summary is the first line of a description, cut at its first sentence
// if longer than maxSummary, and at maxSummary if that is not enough.
func summary(desc string) string {
	line, _, _ := strings.Cut(desc, "\n")
	line = strings.TrimSpace(line)
	if len(line) <= maxSummary {
		return line
	}
	if i := strings.Index(line, ". "); i > 0 && i < maxSummary {
		return line[:i+1]
	}
	cut := maxSummary
	for cut > 0 && !utf8.RuneStart(line[cut]) {
		cut--
	}
	return strings.TrimSpace(line[:cut]) + "…"
}

// errMCPFailed marks the span of a call whose tool returned an error.
// The error's text is the tool's output, so it stays out of the span.
var (
	errMCPFailed = errors.New("the tool returned an error")
	errMCPCall   = errors.New("the server did not answer the call")
)

// runner returns the handler of an MCP tool's calls.
func runner(name string, session *mcp.ClientSession, t *mcp.Tool, gate func(context.Context, *mcp.Tool, json.RawMessage) error) func(context.Context, json.RawMessage) (client.Result, error) {
	return func(ctx context.Context, input json.RawMessage) (client.Result, error) {
		if gate != nil {
			if err := gate(ctx, t, input); err != nil {
				return client.Result{}, err
			}
		}
		ctx, span := telemetry.Start(ctx, "tools/call "+t.Name, semconv.McpMethodNameToolsCall,
			semconv.GenAIOperationNameExecuteTool, semconv.GenAIToolName(t.Name), telemetry.Source.String(name),
			semconv.McpSessionID(session.ID()))
		defer span.End()
		params := &mcp.CallToolParams{Name: t.Name, Arguments: input}
		// The server's spans join the turn's trace (the MCP semantic
		// conventions carry it in _meta).
		if tc := telemetry.Inject(ctx); tc != nil {
			params.Meta = mcp.Meta{}
			for k, v := range tc {
				params.Meta[k] = v
			}
		}
		res, err := session.CallTool(ctx, params)
		if err != nil {
			telemetry.Fail(span, errMCPCall)
			return client.Result{}, fmt.Errorf("%s %s: %w", name, t.Name, err)
		}
		out, err := result(res)
		if err != nil {
			telemetry.Fail(span, errMCPFailed)
		}
		return out, err
	}
}

// result turns a call's result into den's: the structured content if
// there is one, else the content as one JSON value if it is one, else
// its text, as a JSON string. Content den cannot show the model, such as
// an image, becomes a line that says what it was. A result the tool marks
// as an error is the call's error, its text what the model reads.
func result(res *mcp.CallToolResult) (client.Result, error) {
	if res.IsError {
		text := strings.TrimSpace(contentText(res.Content))
		if text == "" {
			text = "the tool failed and said nothing"
		}
		return client.Result{}, errors.New(text)
	}
	if res.StructuredContent != nil {
		data, err := json.Marshal(res.StructuredContent)
		return client.Result{JSON: data}, err
	}
	text := contentText(res.Content)
	if strings.TrimSpace(text) == "" {
		return client.Result{}, nil
	}
	if len(res.Content) == 1 && json.Valid([]byte(text)) {
		trimmed := strings.TrimSpace(text)
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			return client.Result{JSON: json.RawMessage(trimmed)}, nil
		}
	}
	data, err := json.Marshal(text)
	return client.Result{JSON: data}, err
}

// contentText joins a result's content into text, with a blank line
// between parts.
func contentText(content []mcp.Content) string {
	parts := make([]string, 0, len(content))
	for _, c := range content {
		parts = append(parts, part(c))
	}
	return strings.Join(parts, "\n\n")
}

// part is one part of a result as text.
func part(c mcp.Content) string {
	switch c := c.(type) {
	case *mcp.TextContent:
		return c.Text
	case *mcp.ImageContent:
		return fmt.Sprintf("[an image, %s, %d bytes, not shown]", c.MIMEType, len(c.Data))
	case *mcp.AudioContent:
		return fmt.Sprintf("[audio, %s, %d bytes, not shown]", c.MIMEType, len(c.Data))
	case *mcp.ResourceLink:
		return fmt.Sprintf("[a link to %s: %s]", c.Name, c.URI)
	case *mcp.EmbeddedResource:
		r := c.Resource
		if r == nil {
			return ""
		}
		if r.Text != "" || r.Blob == nil {
			return r.Text
		}
		return fmt.Sprintf("[%s, %s, %d bytes, not shown]", r.URI, r.MIMEType, len(r.Blob))
	default:
		return fmt.Sprintf("[content of type %T, not shown]", c)
	}
}
