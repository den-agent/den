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
// A runtime that lacks one of a turn's skills fetches it from the skill's
// URL, if the turn gives one. If it still lacks it, it refuses the turn,
// and Start uploads what it lacks, with Bundle, and sends the turn again.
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
	"slices"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/telemetry"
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
	// Bundle opens a skill's bundle (tar.zst), for a runtime that does not
	// have it yet. nil means a turn naming a skill the runtime lacks fails
	// with a *RefusalError of code api.CodeMissingSkills.
	Bundle func(ctx context.Context, skill api.Skill) (io.ReadCloser, error)
}

// ErrBusy means the conversation already has a turn running.
var ErrBusy = errors.New("den: a turn is already running in this conversation")

// ErrNoTurn means the turn a control names is not running, or is ending.
var ErrNoTurn = errors.New("den: no such turn is running")

// RefusalError is a request the runtime refused, such as a turn with a bad
// request (api.CodeBadRequest), skills it does not have
// (api.CodeMissingSkills) or no room (api.CodeUnavailable).
type RefusalError struct {
	Code          string // one of the api.Code constants
	Message       string
	MissingSkills []string // api.CodeMissingSkills: the digests of the skills to upload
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
// context, so the runtime's spans join the caller's trace. Its answer is
// 200, or a *StatusError.
func (c *Client) invoke(ctx context.Context, conversation, contentType string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set(api.SessionHeader, conversation)
	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(req.Header))
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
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
		return &RefusalError{Code: e.Code, Message: e.Error, MissingSkills: e.MissingSkills}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

// PutSkill uploads a skill's bundle, a tar.zst whose sha256 is digest
// ("sha256:<hex>"), for a conversation, whose runtime is the one that
// keeps it on AgentCore. The runtime checks the hash and the skill's
// SKILL.md. Start uploads the skills a runtime lacks by itself, given
// Bundle.
func (c *Client) PutSkill(ctx context.Context, conversation, digest string, bundle io.Reader) error {
	resp, err := c.invoke(ctx, conversation, "application/zstd", bundle)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	var added api.Added
	if err = answer(resp.Body, &added); err != nil {
		return err
	}
	if added.Digest != digest {
		return fmt.Errorf("den: the bundle sent is %s, not %s", added.Digest, digest)
	}
	return nil
}

// upload uploads the skills of req that missing names.
func (c *Client) upload(ctx context.Context, req api.TurnRequest, missing []string) error {
	for _, digest := range missing {
		i := slices.IndexFunc(req.Skills, func(s api.Skill) bool { return s.Digest == digest })
		if i < 0 {
			return fmt.Errorf("den: the runtime lacks %s, which the turn does not name", digest)
		}
		if err := c.uploadOne(ctx, req.ConversationID, req.Skills[i]); err != nil {
			return fmt.Errorf("den: upload skill %s: %w", req.Skills[i].Name, err)
		}
	}
	return nil
}

func (c *Client) uploadOne(ctx context.Context, conversation string, skill api.Skill) error {
	bundle, err := c.Bundle(ctx, skill)
	if err != nil {
		return err
	}
	defer func() { _ = bundle.Close() }()
	return c.PutSkill(ctx, conversation, skill.Digest, bundle)
}

// Start starts a turn with sources as its tools, and returns its stream.
// The turn runs while the stream is read: read Events to the end, or
// Close the stream to leave early, which ends the turn.
//
// Sources with no tools are left out, so a source filtered to nothing
// needs no special case. Skills the runtime lacks are uploaded with Bundle
// first.
func (c *Client) Start(ctx context.Context, req api.TurnRequest, sources ...*Source) (*Stream, error) {
	var used []*Source
	for _, s := range sources {
		if len(s.tools) == 0 {
			continue
		}
		used = append(used, s)
		if s.den {
			req.MemoryTool = true
			continue
		}
		spec := api.Source{Name: s.name}
		for _, t := range s.tools {
			spec.Tools = append(spec.Tools, t.Spec)
		}
		req.Sources = append(req.Sources, spec)
	}
	ctx, cancel := context.WithCancel(ctx)
	body, err := c.send(ctx, req)
	if r, ok := errors.AsType[*RefusalError](err); ok && r.Code == api.CodeMissingSkills && c.Bundle != nil {
		if err = c.upload(ctx, req, r.MissingSkills); err == nil {
			body, err = c.send(ctx, req)
		}
	}
	if err != nil {
		cancel()
		return nil, err
	}
	return &Stream{c: c, req: req, sources: used, ctx: ctx, cancel: cancel, body: body}, nil
}

// send sends the turn and returns its stream.
func (c *Client) send(ctx context.Context, req api.TurnRequest) (io.ReadCloser, error) {
	data, err := json.Marshal(api.Invocation{Turn: &req})
	if err != nil {
		return nil, err
	}
	resp, err := c.invoke(ctx, req.ConversationID, "application/json", bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); mt == "text/event-stream" {
		return resp.Body, nil
	}
	defer func() { _ = resp.Body.Close() }()
	err = answer(resp.Body, nil)
	if r, ok := errors.AsType[*RefusalError](err); ok && r.Code == api.CodeBusy {
		return nil, ErrBusy
	}
	if err == nil {
		err = errors.New("den: the turn was answered without a stream")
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

// Events returns the turn's events as they come: text and reasoning as it
// streams, tool calls and their results, and each finished step, whose
// Messages are what to store. It runs the calls the model makes to the
// turn's tools meanwhile, each in its own goroutine. It ends with the
// turn; then Result says how.
func (s *Stream) Events() iter.Seq[agent.Event] {
	return func(yield func(agent.Event) bool) {
		defer s.Close()
		sc := bufio.NewScanner(s.body)
		sc.Buffer(make([]byte, 64<<10), 64<<20)
		var name string
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				name = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				if !s.handle(name, []byte(strings.TrimPrefix(line, "data: ")), yield) {
					return
				}
			default: // a comment (keepalive) or the blank line that ends an event
			}
		}
		if s.result == nil {
			s.err = cmp.Or(sc.Err(), errors.New("den: the stream ended without a result"))
		}
	}
}

// handle reads one event. It returns false to stop reading.
func (s *Stream) handle(name string, data []byte, yield func(agent.Event) bool) bool {
	switch name {
	case api.EventResult:
		var res api.TurnResult
		if err := json.Unmarshal(data, &res); err != nil {
			s.err = fmt.Errorf("den: read the result: %w", err)
			return false
		}
		s.result = &res
		return true
	case api.EventCall:
		var c api.Call
		if err := json.Unmarshal(data, &c); err != nil {
			s.c.log().Error("den: read a call", "error", err)
			return true
		}
		s.calls.Go(func() { s.runCall(c) })
		return true
	default:
		var e agent.Event
		if err := json.Unmarshal(data, &e); err != nil {
			s.err = fmt.Errorf("den: read a %s event: %w", name, err)
			return false
		}
		return yield(e)
	}
}

// runCall runs a call and sends its result. The runtime waits for it as
// long as the command that made the call runs, so a handler may wait for a
// person; a result that comes after the command was killed or the turn
// ended is refused.
//
// The handler runs in a span, in the caller's tracer provider, that is the
// child of the runtime's span for the call. Its error marks the span failed
// but stays out of it: the model reads it, so it is the tool's output.
func (s *Stream) runCall(c api.Call) {
	ctx, span := telemetry.Start(telemetry.Extract(s.ctx, c.TraceContext), "execute_tool "+c.Tool,
		semconv.GenAIOperationNameExecuteTool, semconv.GenAIToolName(c.Tool), telemetry.Source.String(c.Source))
	defer span.End()
	ctx = context.WithValue(ctx, callKey{}, Call{
		ConversationID: s.req.ConversationID, TurnID: s.req.TurnID, ID: c.ID, Source: c.Source, Tool: c.Tool,
	})
	ctx = context.WithValue(ctx, clientKey{}, s.c)
	res, err := run(ctx, s.sources, c)
	out := api.CallResult{ConversationID: s.req.ConversationID, TurnID: s.req.TurnID, CallID: c.ID}
	var declined *DeclinedError
	switch {
	case errors.As(err, &declined): // not a fault: a person said no
		span.SetAttributes(telemetry.Declined.Bool(true))
		out.Declined = &api.Declined{Reason: declined.Reason}
	case err != nil:
		telemetry.Fail(span, errToolFailed)
		out.Error = err.Error()
	default:
		out.Output, out.Pending = res.JSON, res.Pending
	}
	pctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
	defer cancel()
	err = s.c.call(pctx, s.req.ConversationID, api.Invocation{CallResult: &out}, nil)
	if err != nil && s.ctx.Err() == nil {
		s.c.log().Warn("den: post a call's result", "conversation", s.req.ConversationID, "call", c.ID, "tool", c.Source+" "+c.Tool, "error", err)
	}
}

// errToolFailed marks the span of a call whose handler returned an error.
var errToolFailed = errors.New("the tool returned an error")

// Result returns the turn's result once Events has ended. The error is
// set when the stream ended without one, for example because the
// connection broke; the turn then ended without a result to store.
func (s *Stream) Result() (api.TurnResult, error) {
	if s.result == nil {
		return api.TurnResult{}, cmp.Or(s.err, errors.New("den: the turn has not ended; read Events first"))
	}
	return *s.result, nil
}

// Close ends the stream, which cancels the turn if it is still running,
// and waits for the calls being run.
func (s *Stream) Close() {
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
func (c *Client) Steer(ctx context.Context, conversation, turn, content, turnContext string) error {
	return c.control(ctx, api.ControlRequest{ConversationID: conversation, TurnID: turn, Action: api.ActionSteer, Content: content, Context: turnContext})
}

func (c *Client) control(ctx context.Context, req api.ControlRequest) error {
	err := c.call(ctx, req.ConversationID, api.Invocation{Control: &req}, nil)
	if r, ok := errors.AsType[*RefusalError](err); ok && r.Code == api.CodeNoTurn {
		return ErrNoTurn
	}
	return err
}
