// Package mcpsource gives a turn the tools of an MCP server: it lists
// them over a session the caller opened, and returns them as a
// client.Source whose handlers call the server.
//
//	session, err := mcp.NewClient(&mcp.Implementation{Name: "shop"}, nil).Connect(ctx, transport, nil)
//	tickets, skipped, err := mcpsource.New(ctx, "tickets", session)
//	stream, err := c.Start(ctx, req, tickets)
//
// The caller opens the session, with the user's credentials, and keeps
// it (R-CLIENT-03). One session per user and server, reused from turn to
// turn, lists the tools once. Transport builds the transport of a server a
// plugin names.
//
// A tool den cannot take, such as one whose name agent-tool cannot run,
// is left out and returned in skipped, with why.
package mcpsource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/client"
	"github.com/den-agent/den/source"
	"github.com/den-agent/den/telemetry"
)

// Skipped is a server's tool that the source leaves out, and why.
type Skipped struct {
	Tool string
	Why  string
}

// Option sets something about a source New returns.
type Option func(*options)

type options struct {
	gate       func(ctx context.Context, t *mcp.Tool, input json.RawMessage) error
	upload     UploadFunc
	background []string
}

// UploadFunc saves a file of a result where the runtime can fetch it, such
// as the caller's bucket, and returns a URL at one of the runtime's
// ATTACHMENT_ORIGINS, such as a presigned GET. ctx is the call's.
type UploadFunc func(ctx context.Context, name, mediaType string, data []byte) (url string, err error)

// Upload makes the images, audio and blobs of a result files in the
// workspace, saved with upload and fetched by the runtime
// (api.Attachment), rather than a line that says what was not shown. A
// file upload fails for stays such a line.
func Upload(upload UploadFunc) Option {
	return func(o *options) { o.upload = upload }
}

// Gate runs gate before each call, with the server's tool, whose
// annotations say whether it only reads or may destroy, and the call's
// input. An error stops the call and is what the model reads; gate may
// hold the call for a person and return client.Declined, or
// client.Awaiting to leave the decision for later. Source.Run, which
// carries out an approved call, runs gate again, so gate must let that
// call through, such as by a value in ctx.
func Gate(gate func(ctx context.Context, t *mcp.Tool, input json.RawMessage) error) Option {
	return func(o *options) { o.gate = gate }
}

// Background marks the named tools Background (source.Tool): a call
// returns at once and its result comes as a notice after the answer, for a
// slow tool whose result the work does not need. Others are left as they are.
func Background(names ...string) Option {
	return func(o *options) { o.background = append(o.background, names...) }
}

// New lists the tools of the server session is connected to and returns
// them as a source named name, in the server's order: F-CLIENT-05. It
// fails only if the server cannot list its tools.
func New(ctx context.Context, name string, session *mcp.ClientSession, opts ...Option) (*client.Source, []Skipped, error) {
	tools, skipped, err := list(ctx, name, session, opts...)
	if err != nil {
		return nil, nil, err
	}
	return client.NewSource(name, tools...), skipped, nil
}

// list lists the server's tools in den's shape: F-CLIENT-05.
func list(ctx context.Context, name string, session *mcp.ClientSession, opts ...Option) (tools []client.Tool, skipped []Skipped, err error) {
	// 1.
	ctx, span := telemetry.Start(ctx, "tools/list "+name, semconv.McpMethodNameToolsList, telemetry.Source.String(name))
	defer func() { telemetry.End(span, err) }()
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	for t, err := range session.Tools(ctx, nil) {
		if err != nil {
			return nil, nil, fmt.Errorf("mcp %s: list the tools: %w", name, err) // E1
		}
		tool, why := convert(t) // 2.
		if why != "" {          // A1
			skipped = append(skipped, Skipped{Tool: t.Name, Why: why})
			continue
		}
		tool.Spec.Background = slices.Contains(o.background, t.Name)
		tool.Run = runner(name, session, t, o) // 3.
		tools = append(tools, tool)
	}
	return tools, skipped, nil
}

// maxSummary is the most bytes of a tool's description its line in the
// prompt shows; the rest is in its help.
const maxSummary = 200

// convert turns an MCP tool into den's shape, or says why it cannot
// (F-CLIENT-05's step 2).
func convert(t *mcp.Tool) (tool client.Tool, why string) {
	if !source.ValidName(t.Name) {
		return client.Tool{}, "its name is not one agent-tool can run: letters, digits, _, . and -, starting with a letter, at most 64, and not help"
	}
	spec := source.Tool{Name: t.Name, ReadOnly: t.Annotations != nil && t.Annotations.ReadOnlyHint}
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

// runner returns the handler of an MCP tool's calls: F-CLIENT-06.
func runner(name string, session *mcp.ClientSession, t *mcp.Tool, o options) func(context.Context, json.RawMessage) (client.Result, error) {
	return func(ctx context.Context, input json.RawMessage) (client.Result, error) {
		// 1.
		if o.gate != nil {
			if err := o.gate(ctx, t, input); err != nil {
				return client.Result{}, err // E1
			}
		}
		// 2.
		ctx, span := telemetry.Start(ctx, "tools/call "+t.Name, semconv.McpMethodNameToolsCall,
			semconv.GenAIOperationNameExecuteTool, semconv.GenAIToolName(t.Name), telemetry.Source.String(name),
			semconv.McpSessionID(session.ID()))
		defer span.End()
		params := &mcp.CallToolParams{Name: t.Name, Arguments: input}
		// The MCP semantic conventions carry the trace context in _meta.
		if tc := telemetry.Inject(ctx); tc != nil {
			params.Meta = mcp.Meta{}
			for k, v := range tc {
				params.Meta[k] = v
			}
		}
		res, err := session.CallTool(ctx, params)
		if err != nil { // E2
			telemetry.Fail(span, errMCPCall)
			return client.Result{}, fmt.Errorf("%s %s: %w", name, t.Name, err)
		}
		// 3.
		var files []api.Attachment
		if o.upload != nil && !res.IsError {
			res.Content, files = uploadParts(ctx, t.Name, res.Content, o.upload)
		}
		out, err := result(res) // 4.
		if err != nil {
			telemetry.Fail(span, errMCPFailed)
		}
		out.Attachments = files
		return out, err
	}
}

// result turns a call's result into den's: F-CLIENT-06's step 4
// (R-CLIENT-04, R-CLIENT-05). A result the tool marks as an error is the
// call's error, its text what the model reads.
func result(res *mcp.CallToolResult) (client.Result, error) {
	if res.IsError { // E3
		text := strings.TrimSpace(contentText(res.Content))
		if text == "" {
			text = msgSilentFailure
		}
		return client.Result{}, errors.New(text)
	}
	if res.StructuredContent != nil {
		data, err := json.Marshal(res.StructuredContent)
		return client.Result{JSON: data}, err
	}
	text := contentText(res.Content)
	if strings.TrimSpace(text) == "" {
		return client.Result{}, nil // A2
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
		parts = append(parts, msgPart(c))
	}
	return strings.Join(parts, "\n\n")
}

// msgSilentFailure is the error of a call the tool marked as failed with
// no text.
const msgSilentFailure = "the tool failed and said nothing"

// msgPart is one part of a result as text.
func msgPart(c mcp.Content) string {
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

// uploadParts is F-CLIENT-06's step 3: it returns the content without the
// parts it uploaded, and their attachments. A part upload fails for stays.
// The files are named for the tool: screenshot.png, or screenshot-1.png,
// screenshot-2.png when there are several; a blob keeps the name its URI
// ends with.
func uploadParts(ctx context.Context, tool string, content []mcp.Content, upload UploadFunc) ([]mcp.Content, []api.Attachment) {
	type file struct {
		name, mediaType string
		data            []byte
	}
	var found []int
	files := map[int]file{}
	for i, c := range content {
		var f file
		switch c := c.(type) {
		case *mcp.ImageContent:
			f = file{mediaType: c.MIMEType, data: c.Data}
		case *mcp.AudioContent:
			f = file{mediaType: c.MIMEType, data: c.Data}
		case *mcp.EmbeddedResource:
			if c.Resource == nil || c.Resource.Blob == nil {
				continue
			}
			f = file{mediaType: c.Resource.MIMEType, data: c.Resource.Blob}
			if u, err := url.Parse(c.Resource.URI); err == nil && path.Ext(u.Path) != "" {
				f.name = path.Base(u.Path)
			}
		default:
			continue
		}
		if len(found) == api.MaxAttachments {
			break
		}
		found = append(found, i)
		files[i] = f
	}
	var out []api.Attachment
	kept := make([]mcp.Content, 0, len(content))
	for i, c := range content {
		f, ok := files[i]
		if !ok {
			kept = append(kept, c)
			continue
		}
		if f.name == "" {
			f.name = tool
			if len(found) > 1 {
				f.name += "-" + strconv.Itoa(len(out)+1)
			}
			f.name += extension(f.mediaType)
		}
		u, err := upload(ctx, f.name, f.mediaType, f.data)
		if err != nil { // A1
			kept = append(kept, c)
			continue
		}
		sum := sha256.Sum256(f.data)
		out = append(out, api.Attachment{Name: f.name, URL: u, Digest: "sha256:" + hex.EncodeToString(sum[:])})
	}
	return kept, out
}

// extension is a file's extension for a media type: the usual one for
// the types a tool most often returns, ".bin" when none is known.
func extension(mediaType string) string {
	base, _, _ := mime.ParseMediaType(mediaType)
	switch base {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "audio/mpeg":
		return ".mp3"
	case "audio/wav", "audio/x-wav":
		return ".wav"
	case "application/pdf":
		return ".pdf"
	}
	if exts, err := mime.ExtensionsByType(base); err == nil && len(exts) > 0 {
		return exts[0]
	}
	return ".bin"
}
