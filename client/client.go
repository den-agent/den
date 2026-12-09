// Package client calls a den runtime: it starts turns, follows their
// streams, runs the calls the model makes to the turn's tools, and sends
// a running turn's controls.
//
//	shop := client.NewSource("shop",
//		client.NewTool("listOrders", "List orders, newest first.", listOrders),
//		client.NewTool("cancelOrder", "Cancel an order.", cancelOrder),
//	)
//	stream, err := c.Start(ctx, api.TurnRequest{...}, shop.Only(allowed...))
//	for e := range stream.Events() {
//		// store e.Messages of each step
//	}
//	res, err := stream.Result()
//
// A turn with skills needs SkillURLs among its sources: when the model
// loads a skill whose bundle the runtime lacks, the runtime asks for a URL
// to fetch it from, such as a presigned GET on the caller's bucket. A turn
// with plugins needs PluginURLs, for the same.
package client

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/telemetry"
)

// Client is a den runtime's API.
type Client struct {
	// URL is the runtime's invocation URL: http://agent:8080/invocations
	// in a cluster, or an AgentCore runtime's
	// https://bedrock-agentcore.<region>.amazonaws.com/runtimes/<escaped ARN>/invocations,
	// with an HTTP client that signs its requests. On AgentCore a
	// conversation's ID is its session's, so it must be 33 to 256
	// characters.
	URL  string
	HTTP *http.Client // nil means a client without a timeout, since a turn streams for minutes
	Log  *slog.Logger // receives what cannot be returned, such as a call result that failed to post; nil means slog.Default()
}

// ErrBusy means the conversation already has a turn running.
var ErrBusy = errors.New("den: a turn is already running in this conversation")

// ErrNoTurn means the turn a control names is not running, or is ending.
var ErrNoTurn = errors.New("den: no such turn is running")

// RefusalError is a request the runtime refused, such as a turn with a bad
// request (api.CodeBadRequest) or no room (api.CodeUnavailable).
type RefusalError struct {
	Code    string // one of the api.Code constants
	Message string
}

func (e *RefusalError) Error() string { return fmt.Sprintf("den: %s: %s", e.Code, e.Message) }

// StatusError is an answer that is not 200, such as an error
// of AgentCore's own, such as throttling (429).
type StatusError struct {
	Code    int
	Message string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("den: %d %s: %s", e.Code, http.StatusText(e.Code), e.Message)
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *Client) log() *slog.Logger {
	if c.Log != nil {
		return c.Log
	}
	return slog.Default()
}

// invoke posts body to the runtime for a conversation, with ctx's trace
// context, so the runtime's spans join the caller's trace: F-CLIENT-01's
// step 3 for a turn. Its answer is 200, or a *StatusError.
func (c *Client) invoke(ctx context.Context, conversation, contentType string, body io.Reader) (*http.Response, error) {
	// 3.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set(api.SessionHeader, conversation)
	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(req.Header))
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, err // E2
	}
	if resp.StatusCode != http.StatusOK { // E3
		defer func() { _ = resp.Body.Close() }()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		msg := strings.TrimSpace(string(data))
		var e api.Error
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			msg = e.Error
		}
		return nil, &StatusError{Code: resp.StatusCode, Message: msg}
	}
	return resp, nil
}

// call sends an invocation whose answer is JSON, and decodes the answer
// into out unless it is a refusal or out is nil.
func (c *Client) call(ctx context.Context, conversation string, inv api.Invocation, out any) error {
	data, err := json.Marshal(inv)
	if err != nil {
		return err
	}
	resp, err := c.invoke(ctx, conversation, "application/json", bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	return answer(resp.Body, out)
}

// answer reads a JSON answer: a refusal, or what is decoded into out.
func answer(body io.Reader, out any) error {
	data, err := io.ReadAll(io.LimitReader(body, 1<<20))
	if err != nil {
		return err
	}
	var e api.Error
	if err = json.Unmarshal(data, &e); err != nil {
		return fmt.Errorf("den: an answer that is not JSON: %w", err)
	}
	if e.Code != "" {
		return &RefusalError{Code: e.Code, Message: e.Error}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

// Start starts a turn with sources as its tools, and returns its stream:
// F-CLIENT-01. The turn runs while the stream is read: read Events to the
// end, or Close the stream to leave early, which ends the turn.
//
// Sources with no tools are left out, so a source filtered to nothing
// needs no special case. A turn with skills needs SkillURLs among them,
// and one with plugins PluginURLs; a turn whose Egress asks needs Egress.
func (c *Client) Start(ctx context.Context, req api.TurnRequest, sources ...*Source) (*Stream, error) {
	// 1.
	var used []*Source
	urls, pluginURLs, asks, guard := false, false, false, false
	for _, s := range sources {
		if len(s.tools) == 0 {
			continue
		}
		used = append(used, s)
		switch s.kind {
		case kindMemory:
			req.MemoryTool = true
			continue
		case kindSkills:
			urls = true
			continue
		case kindPlugins:
			pluginURLs = true
			continue
		case kindEgress:
			asks = true
			continue
		case kindGuard:
			guard = true
			if req.Guard == nil {
				req.Guard = &api.Guard{}
			}
			continue
		default:
		}
		spec := api.Source{Name: s.name}
		for _, t := range s.tools {
			spec.Tools = append(spec.Tools, t.Spec)
		}
		req.Sources = append(req.Sources, spec)
	}
	// 2.
	if len(req.Skills) > 0 && !urls { // E1
		return nil, errors.New("den: the turn has skills, but no SkillURLs source to give their bundles")
	}
	if len(req.Plugins) > 0 && !pluginURLs { // E1
		return nil, errors.New("den: the turn has plugins, but no PluginURLs source to give their bundles")
	}
	if req.Egress != nil && req.Egress.Ask && !asks { // E1
		return nil, errors.New("den: the turn asks for hosts, but has no Egress source to answer")
	}
	if req.Guard != nil && !guard { // E1
		return nil, errors.New("den: the turn has a guard, but no Guard source to check with")
	}
	ctx, cancel := context.WithCancel(ctx)
	body, err := c.send(ctx, req)
	if err != nil {
		cancel()
		return nil, err
	}
	return &Stream{c: c, req: req, sources: used, ctx: ctx, cancel: cancel, body: body}, nil
}

// send sends the turn and returns its stream: F-CLIENT-01's steps 3 and 4.
func (c *Client) send(ctx context.Context, req api.TurnRequest) (io.ReadCloser, error) {
	data, err := json.Marshal(api.Invocation{Turn: &req})
	if err != nil {
		return nil, err
	}
	resp, err := c.invoke(ctx, req.ConversationID, "application/json", bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	// 4.
	if mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); mt == "text/event-stream" {
		return resp.Body, nil
	}
	defer func() { _ = resp.Body.Close() }()
	err = answer(resp.Body, nil) // E5
	if r, ok := errors.AsType[*RefusalError](err); ok && r.Code == api.CodeBusy {
		return nil, ErrBusy // E4
	}
	if err == nil {
		err = errors.New("den: the turn was answered without a stream") // E6
	}
	return nil, err
}

// Stream is a running turn.
type Stream struct {
	c       *Client
	req     api.TurnRequest
	sources []*Source
	ctx     context.Context //nolint:containedctx // the turn's, for its calls
	cancel  context.CancelFunc
	body    io.ReadCloser

	calls  sync.WaitGroup
	result *api.TurnResult
	err    error
}

// maxEvent is the longest line of a turn's stream the client reads.
const maxEvent = 64 << 20

// Events returns the turn's events as they come: text and reasoning as it
// streams, tool calls and their results, and each finished step, whose
// Messages are what to store. It runs the calls the model makes to the
// turn's tools meanwhile, each in its own goroutine. It ends with the
// turn; then Result says how. It is F-CLIENT-02.
func (s *Stream) Events() iter.Seq[agent.Event] {
	return func(yield func(agent.Event) bool) {
		defer s.Close()
		// 1.
		sc := bufio.NewScanner(s.body)
		sc.Buffer(make([]byte, 64<<10), maxEvent)
		var name string
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				name = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				if !s.handle(name, []byte(strings.TrimPrefix(line, "data: ")), yield) {
					return // A1, E3, E4
				}
			default: // a comment (keepalive) or the blank line that ends an event
			}
		}
		if s.result == nil { // E1
			s.err = cmp.Or(sc.Err(), errors.New("den: the stream ended without a result"))
		}
	}
}

// handle reads one event, F-CLIENT-02's steps 2 to 4. It returns false to
// stop reading.
func (s *Stream) handle(name string, data []byte, yield func(agent.Event) bool) bool {
	switch name {
	case api.EventResult:
		// 4.
		var res api.TurnResult
		if err := json.Unmarshal(data, &res); err != nil {
			s.err = fmt.Errorf("den: read the result: %w", err) // E4
			return false
		}
		s.result = &res
		return true
	case api.EventCall:
		// 2.
		var c api.Call
		if err := json.Unmarshal(data, &c); err != nil {
			var id struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(data, &id) != nil || id.ID == "" { // E6
				s.err = fmt.Errorf("den: read a call: %w", err)
				return false
			}
			// A2
			s.c.log().Error("den: read a call", "call", id.ID, "error", err)
			s.calls.Go(func() {
				s.post(api.CallResult{ConversationID: s.req.ConversationID, TurnID: s.req.TurnID, CallID: id.ID, Error: msgCallUnread(err)}, "")
			})
			return true
		}
		s.calls.Go(func() { s.runCall(c) })
		return true
	default:
		// 3.
		var e agent.Event
		if err := json.Unmarshal(data, &e); err != nil {
			s.err = fmt.Errorf("den: read a %s event: %w", name, err) // E3
			return false
		}
		return yield(e) // A1: false when the caller stops
	}
}

// callResultTimeout is how long posting a call's result may take.
const callResultTimeout = 30 * time.Second

// runCall runs a call and posts its result: F-CLIENT-03. The handler's
// span is in the caller's tracer provider, the child of the runtime's span
// for the call.
func (s *Stream) runCall(c api.Call) {
	// 1.
	ctx, span := telemetry.Start(telemetry.Extract(s.ctx, c.TraceContext), "execute_tool "+c.Tool,
		semconv.GenAIOperationNameExecuteTool, semconv.GenAIToolName(c.Tool), telemetry.Source.String(c.Source))
	defer span.End()
	ctx = context.WithValue(ctx, callKey{}, Call{
		ConversationID: s.req.ConversationID, TurnID: s.req.TurnID, ID: c.ID, Source: c.Source, Tool: c.Tool, Agent: c.Agent, ToolCallID: c.ToolCallID,
	})
	ctx = context.WithValue(ctx, clientKey{}, s.c)
	res, err := run(ctx, s.sources, c)
	// 4.
	out := api.CallResult{ConversationID: s.req.ConversationID, TurnID: s.req.TurnID, CallID: c.ID}
	var declined *DeclinedError
	var awaiting *AwaitingError
	switch {
	case errors.As(err, &declined): // A1, not a fault
		span.SetAttributes(telemetry.Declined.Bool(true))
		out.Declined = &api.Declined{Reason: declined.Reason}
	case errors.As(err, &awaiting): // A4, not a fault
		out.Output, out.Awaiting = awaiting.Output, true
	case err != nil: // A2 · R-CLIENT-02
		telemetry.Fail(span, errToolFailed)
		out.Error = err.Error()
	default:
		out.Output, out.Pending, out.Awaiting, out.Attachments, out.Secrets = res.JSON, res.Pending, res.Awaiting, res.Attachments, res.Secrets
	}
	if out.Awaiting {
		span.SetAttributes(telemetry.Awaiting.Bool(true))
	}
	s.post(out, c.Source+" "+c.Tool)
}

// post posts a call's result: F-CLIENT-03's step 5. tool names the call's
// tool in the log, "" when the call could not be read.
func (s *Stream) post(out api.CallResult, tool string) {
	// 5.
	ctx, cancel := context.WithTimeout(s.ctx, callResultTimeout)
	defer cancel()
	err := s.c.call(ctx, s.req.ConversationID, api.Invocation{CallResult: &out}, nil)
	if err != nil && s.ctx.Err() == nil { // E2
		s.c.log().Warn("den: post a call's result", "conversation", s.req.ConversationID, "call", out.CallID, "tool", tool, "error", err)
	}
}

// msgCallUnread is the error of a call the client could not read, which
// the model reads as the call's.
func msgCallUnread(err error) string {
	return "the caller could not read the call, so it did not run: " + err.Error()
}

// errToolFailed marks the span of a call whose handler returned an error.
var errToolFailed = errors.New("the tool returned an error")

// Result returns the turn's result once Events has ended. The error is
// set when the stream ended without one, for example because the
// connection broke; the turn then ended without a result to store. It is
// F-CLIENT-02's step 4.
func (s *Stream) Result() (api.TurnResult, error) {
	if s.result == nil { // E1, E3, E4, E5
		return api.TurnResult{}, cmp.Or(s.err, errors.New("den: the turn has not ended; read Events first"))
	}
	return *s.result, nil
}

// Close ends the stream, which cancels the turn if it is still running,
// and waits for the calls being run: F-CLIENT-02 A1.
func (s *Stream) Close() {
	// A1
	s.cancel()
	_ = s.body.Close()
	s.calls.Wait()
}

// Pause pauses a running turn: its running tool calls finish, then it ends
// with stop "paused".
func (c *Client) Pause(ctx context.Context, conversation, turn string) error {
	return c.control(ctx, api.ControlRequest{ConversationID: conversation, TurnID: turn, Action: api.ActionPause})
}

// Stop stops a running turn at once: its running commands are killed.
func (c *Client) Stop(ctx context.Context, conversation, turn string) error {
	return c.control(ctx, api.ControlRequest{ConversationID: conversation, TurnID: turn, Action: api.ActionStop})
}

// Steer adds a user message to a running turn before its next model call.
func (c *Client) Steer(ctx context.Context, conversation, turn string, m Message) error {
	return c.control(ctx, api.ControlRequest{
		ConversationID: conversation, TurnID: turn, Action: api.ActionSteer,
		Content: m.Content, Context: m.Context, Skills: m.Skills, Attachments: m.Attachments, Meta: m.Meta,
		Decisions: m.Decisions,
	})
}

// Aside asks the model a question aside of a running turn, such as what
// it has done so far or why, and returns its answer: F-CLIENT-04. The turn
// goes on as it was, and nothing is added to its history, so the caller
// shows the answer apart from the conversation and does not store it. A
// failed model call is the answer's Error. With no turn running, send a
// turn with api.TurnRequest.Aside instead.
func (c *Client) Aside(ctx context.Context, conversation, turn, question string) (api.AsideAnswer, error) {
	var out api.AsideAnswer
	req := api.ControlRequest{ConversationID: conversation, TurnID: turn, Action: api.ActionAside, Content: question}
	err := c.call(ctx, conversation, api.Invocation{Control: &req}, &out) // 1.
	// 2.
	if r, ok := errors.AsType[*RefusalError](err); ok && r.Code == api.CodeNoTurn {
		return out, ErrNoTurn // E1
	}
	return out, err // E2
}

// Message is what a user sends in a steer, as in a turn's newest user
// message: what they wrote, its Context, the skills they chose for it,
// the files they attached, and the caller's Meta. Decisions are
// decisions on calls that were awaiting, which may come with no Content.
type Message struct {
	Content     string
	Context     string
	Skills      []string
	Attachments []api.Attachment
	Meta        json.RawMessage
	Decisions   []api.Decision
}

// control sends a control: F-CLIENT-04.
func (c *Client) control(ctx context.Context, req api.ControlRequest) error {
	err := c.call(ctx, req.ConversationID, api.Invocation{Control: &req}, nil) // 1.
	// 2.
	if r, ok := errors.AsType[*RefusalError](err); ok && r.Code == api.CodeNoTurn {
		return ErrNoTurn // E1
	}
	return err // E2
}
