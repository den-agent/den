// Package client calls a den runtime: it starts turns, follows their
// streams, runs the calls the model makes to the turn's tools, and sends
// a running turn's controls.
//
//	shop := client.NewSource("shop",
//		client.NewTool("listOrders", "List orders, newest first.", listOrders),
//		client.NewTool("cancelOrder", "Cancel an order.", cancelOrder, client.Approval()),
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
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
)

// Client is a den runtime's API.
type Client struct {
	URL  string       // the runtime's base URL
	Key  string       // the deployment's key
	HTTP *http.Client // nil means a client without a timeout, since a turn streams for minutes
	Log  *slog.Logger // receives what cannot be returned, such as a call result that failed to post; nil means slog.Default()
	// Bundle opens a skill's bundle (tar.zst), for a runtime that does not
	// have it yet. nil means a turn naming a skill the runtime lacks fails
	// with a 424 StatusError.
	Bundle func(ctx context.Context, skill api.Skill) (io.ReadCloser, error)
}

// ErrBusy means the conversation already has a turn running.
var ErrBusy = errors.New("den: a turn is already running in this conversation")

// ErrNoTurn means the turn a control names is not running, or is ending.
var ErrNoTurn = errors.New("den: no such turn is running")

// StatusError is a refusal from the runtime, before a turn's stream
// starts: a bad request (400), skills it does not have (424) or a full
// runtime (503).
type StatusError struct {
	Code          int
	Message       string
	MissingSkills []string // 424: the digests of the skills to upload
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

func (c *Client) post(ctx context.Context, path string, body any) (*http.Response, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return c.do(ctx, http.MethodPost, path, "application/json", bytes.NewReader(data))
}

func (c *Client) do(ctx context.Context, method, path, contentType string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(c.URL, "/")+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	if c.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	return c.http().Do(req)
}

// PutSkill uploads a skill's bundle, a tar.zst whose sha256 is digest
// ("sha256:<hex>"). The runtime checks the hash and the skill's SKILL.md.
// Start uploads the skills a runtime lacks by itself, given Bundle.
func (c *Client) PutSkill(ctx context.Context, digest string, bundle io.Reader) error {
	resp, err := c.do(ctx, http.MethodPut, "/v1/skills/"+url.PathEscape(digest), "application/zstd", bundle)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		return refusal(resp)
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
		if err := c.uploadOne(ctx, req.Skills[i]); err != nil {
			return fmt.Errorf("den: upload skill %s: %w", req.Skills[i].Name, err)
		}
	}
	return nil
}

func (c *Client) uploadOne(ctx context.Context, skill api.Skill) error {
	bundle, err := c.Bundle(ctx, skill)
	if err != nil {
		return err
	}
	defer func() { _ = bundle.Close() }()
	return c.PutSkill(ctx, skill.Digest, bundle)
}

// refusal reads a response that is not a success.
func refusal(resp *http.Response) error {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	var body api.Error
	msg := strings.TrimSpace(string(data))
	if json.Unmarshal(data, &body) == nil && body.Error != "" {
		msg = body.Error
	}
	return &StatusError{Code: resp.StatusCode, Message: msg, MissingSkills: body.MissingSkills}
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
		spec := api.Source{Name: s.name}
		for _, t := range s.tools {
			spec.Tools = append(spec.Tools, t.Spec)
		}
		req.Sources = append(req.Sources, spec)
	}
	ctx, cancel := context.WithCancel(ctx)
	body, err := c.send(ctx, req)
	if se, ok := errors.AsType[*StatusError](err); ok && se.Code == http.StatusFailedDependency && c.Bundle != nil {
		if err = c.upload(ctx, req, se.MissingSkills); err == nil {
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
	resp, err := c.post(ctx, "/v1/turns", req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode == http.StatusConflict {
			return nil, ErrBusy
		}
		return nil, refusal(resp)
	}
	return resp.Body, nil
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

// runCall runs a call and posts its result. The runtime gives up on a
// call after its own timeout; a result that comes later gets a 404.
func (s *Stream) runCall(c api.Call) {
	ctx := context.WithValue(s.ctx, callKey{}, Call{
		ConversationID: s.req.ConversationID, TurnID: s.req.TurnID, ID: c.ID, Source: c.Source, Tool: c.Tool,
	})
	res, err := run(ctx, s.sources, c)
	out := api.CallResult{TurnID: s.req.TurnID, Output: res.JSON, Pending: res.Pending}
	if err != nil {
		out = api.CallResult{TurnID: s.req.TurnID, Error: err.Error()}
	}
	pctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
	defer cancel()
	resp, err := s.c.post(pctx, "/v1/turns/"+url.PathEscape(s.req.ConversationID)+"/calls/"+url.PathEscape(c.ID), out)
	if err == nil {
		if resp.StatusCode != http.StatusNoContent {
			err = refusal(resp)
		}
		_ = resp.Body.Close()
	}
	if err != nil && s.ctx.Err() == nil {
		s.c.log().Warn("den: post a call's result", "conversation", s.req.ConversationID, "call", c.ID, "tool", c.Source+" "+c.Tool, "error", err)
	}
}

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
	return c.control(ctx, conversation, "pause", api.ControlRequest{TurnID: turn})
}

// Stop stops a running turn at once: its running commands are killed.
func (c *Client) Stop(ctx context.Context, conversation, turn string) error {
	return c.control(ctx, conversation, "stop", api.ControlRequest{TurnID: turn})
}

// Steer adds a user message to a running turn before its next model call.
func (c *Client) Steer(ctx context.Context, conversation, turn, content, turnContext string) error {
	return c.control(ctx, conversation, "steer", api.ControlRequest{TurnID: turn, Content: content, Context: turnContext})
}

func (c *Client) control(ctx context.Context, conversation, action string, req api.ControlRequest) error {
	resp, err := c.post(ctx, "/v1/turns/"+url.PathEscape(conversation)+"/"+action, req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusNoContent:
		return nil
	case http.StatusNotFound:
		return ErrNoTurn
	default:
		return refusal(resp)
	}
}
