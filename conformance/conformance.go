// Package conformance checks that a harness behaves as den does. den is
// the spec: each case is a turn, the replies a model gives it and the
// results of its tool calls, and its golden file is what den did with it:
// what it sent the model gateway on each model call, and the calls it
// sent the caller. A harness conforms when it does the same, compared as
// JSON.
//
// The harness under test runs on its own, with every setting at its
// default and MODEL_BASE_URL set to the runner's Gateway followed by /v1.
// The harness section of the system prompt states some settings, such as
// the workspace's size, so another value changes what the model reads and
// fails the cases. The runner sends each case's turn as a caller would
// and compares what the gateway received with the case's golden file.
//
// den writes the golden files: go test ./conformance -update. A change to
// what den sends the model changes them in the same commit, and a harness
// that follows den is behind until it passes them again.
package conformance

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"sync"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/client"
	"github.com/den-agent/harness/telemetry"
)

// The model and gateway key every case's turn names. The golden files
// show that the harness passes both to the gateway.
const (
	Model    = "conformance"
	ModelKey = "conformance-key"
)

//go:embed cases
var files embed.FS

// Case is one turn, the model's replies to it, and the results of the
// calls the model makes to the turn's tools.
type Case struct {
	Name        string `json:"-"`
	Description string `json:"description"`
	// Turn is the turn the runner sends. The runner sets its conversation
	// ID, a new one each run, and its model and gateway key.
	Turn    api.TurnRequest `json:"turn"`
	Replies []Reply         `json:"replies"`
	// Results answer the calls to the turn's sources, in the order the
	// calls arrive, so a case makes one call at a time.
	Results []CallResult `json:"results,omitempty"`
}

// CallResult is the result the caller gives one call.
type CallResult struct {
	Output  json.RawMessage `json:"output,omitempty"`
	Error   string          `json:"error,omitempty"`
	Pending bool            `json:"pending,omitempty"`
}

// Outcome is what a harness did with a case: what it sent the model
// gateway on each model call, the calls it sent the caller, how it
// answered the controls, and the turn's result.
type Outcome struct {
	ModelRequests []Request        `json:"model_requests"`
	Calls         []Call           `json:"calls,omitempty"`
	Controls      []ControlOutcome `json:"controls,omitempty"`
	Result        *Result          `json:"result,omitempty"`
}

// ControlOutcome is how the runtime answered a control: Refused is the
// refusal's code, "" when it took the control.
type ControlOutcome struct {
	Action  string `json:"action"`
	Refused string `json:"refused,omitempty"`
}

// Result is the turn's result. Whether it failed counts, and not the
// error's text, which is meant for logs and that each harness words in
// its own way.
type Result struct {
	Stop     string      `json:"stop,omitempty"`
	Failed   bool        `json:"failed,omitempty"`
	Messages any         `json:"messages"` // as stored, for the next turn's history
	Usage    agent.Usage `json:"usage"`
}

// Call is a call to one of the turn's tools, as the caller received it.
type Call struct {
	Source string `json:"source"`
	Tool   string `json:"tool"`
	Input  any    `json:"input"`
}

// Cases returns the cases, in the order of their names.
func Cases() ([]Case, error) {
	names, err := fs.Glob(files, "cases/*.json")
	if err != nil {
		return nil, err
	}
	var out []Case
	for _, name := range names {
		if strings.HasSuffix(name, ".golden.json") {
			continue
		}
		data, err := files.ReadFile(name)
		if err != nil {
			return nil, err
		}
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		var c Case
		if err := dec.Decode(&c); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		c.Name = strings.TrimSuffix(path.Base(name), ".json")
		out = append(out, c)
	}
	return out, nil
}

// GoldenPath is the path of a case's golden file, in this package's
// directory.
func GoldenPath(c Case) string { return "cases/" + c.Name + ".golden.json" }

// Run sends c's turn to the runtime whose invocation URL is target, with
// g scripted with c's replies, answers the turn's calls with c's results,
// and returns what the harness did. A turn that fails returns what it did
// before it failed, and the error.
func Run(ctx context.Context, target string, g *Gateway, c Case) (out Outcome, err error) {
	ctx, span := telemetry.Start(ctx, "conformance "+c.Name)
	defer func() { telemetry.End(span, err) }()
	turn := c.Turn
	turn.ConversationID = "conformance-" + c.Name + "-" + randomHex()
	turn.TurnID = "turn-" + randomHex()
	turn.Model, turn.ModelKey = Model, ModelKey
	cl := &client.Client{URL: target, HTTP: &http.Client{Transport: telemetry.Transport(nil)}}

	// client.Start sends the sources it is given, with their handlers, so
	// the case's sources go to it instead of in the turn.
	calls := &caller{results: c.Results}
	sources := make([]*client.Source, 0, len(turn.Sources))
	for _, s := range turn.Sources {
		tools := make([]client.Tool, 0, len(s.Tools))
		for _, t := range s.Tools {
			tools = append(tools, client.Tool{Spec: t, Run: calls.handler(s.Name, t.Name)})
		}
		sources = append(sources, client.NewSource(s.Name, tools...))
	}
	turn.Sources = nil

	var (
		mu       sync.Mutex
		controls []ControlOutcome
		failures []error
	)
	g.script(c.Replies, func(ctx context.Context, ctl Control) {
		var cerr error
		switch ctl.Action {
		case api.ActionPause:
			cerr = cl.Pause(ctx, turn.ConversationID, turn.TurnID)
		case api.ActionStop:
			cerr = cl.Stop(ctx, turn.ConversationID, turn.TurnID)
		default:
			cerr = cl.Steer(ctx, turn.ConversationID, turn.TurnID, ctl.Content, ctl.Context)
		}
		o := ControlOutcome{Action: ctl.Action}
		if r, ok := errors.AsType[*client.RefusalError](cerr); ok {
			o.Refused, cerr = r.Code, nil
		}
		mu.Lock()
		defer mu.Unlock()
		controls = append(controls, o)
		if cerr != nil {
			failures = append(failures, fmt.Errorf("%s: %w", ctl.Action, cerr))
		}
	})
	defer func() {
		out.ModelRequests, out.Calls = g.recorded(), calls.received
		mu.Lock()
		out.Controls = controls
		err = errors.Join(append([]error{err}, failures...)...)
		mu.Unlock()
	}()

	stream, err := cl.Start(ctx, turn, sources...)
	if err != nil {
		return out, err
	}
	defer stream.Close()
	for range stream.Events() {
	}
	res, err := stream.Result()
	if err != nil {
		return out, err
	}
	var msgs any
	if err := remarshal(res.Messages, &msgs); err != nil {
		return out, err
	}
	out.Result = &Result{Stop: res.Stop, Failed: res.Error != "", Messages: msgs, Usage: res.Usage}
	return out, nil
}

// remarshal turns v into decoded JSON, whose objects are maps, so that it
// encodes with its keys sorted.
func remarshal(v any, out *any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

// caller answers a case's calls with its results, in order, and records
// the calls.
type caller struct {
	mu       sync.Mutex
	results  []CallResult
	received []Call
}

func (c *caller) handler(src, tool string) func(context.Context, json.RawMessage) (client.Result, error) {
	return func(_ context.Context, input json.RawMessage) (client.Result, error) {
		var in any
		if err := json.Unmarshal(input, &in); err != nil {
			in = string(input)
		}
		c.mu.Lock()
		n := len(c.received)
		c.received = append(c.received, Call{Source: src, Tool: tool, Input: in})
		c.mu.Unlock()
		if n >= len(c.results) {
			return client.Result{}, fmt.Errorf("conformance: the case scripts %d call results, and this is call %d", len(c.results), n+1)
		}
		r := c.results[n]
		if r.Error != "" {
			return client.Result{}, errors.New(r.Error)
		}
		return client.Result{JSON: r.Output, Pending: r.Pending}, nil
	}
}

// Encode is the form of a golden file: the outcome as indented JSON, with
// object keys sorted, so that two harnesses that send the same JSON in
// another order encode the same.
func Encode(o Outcome) ([]byte, error) {
	// Request.Body, Call.Input and Result.Messages hold decoded JSON,
	// whose objects are maps, and encoding/json writes a map's keys
	// sorted.
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // the prompts' <tags> stay readable
	enc.SetIndent("", "  ")
	if err := enc.Encode(o); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Check compares what a harness did with c with c's golden file. It
// returns nil when they are the same, and otherwise an error that shows
// where they first differ.
func Check(c Case, got Outcome) error {
	want, err := files.ReadFile(GoldenPath(c))
	if err != nil {
		return fmt.Errorf("%s: no golden file (den writes it: go test ./conformance -update)", c.Name)
	}
	data, err := Encode(got)
	if err != nil {
		return err
	}
	if bytes.Equal(want, data) {
		return nil
	}
	return fmt.Errorf("%s: what the harness did differs from %s\n%s", c.Name, GoldenPath(c), diff(string(want), string(data)))
}

// diff shows the first line where got differs from want, with the lines
// before it. A system prompt is one long line, so a long line is cut to
// the part around the first character that differs.
func diff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	i := 0
	for i < len(w) && i < len(g) && w[i] == g[i] {
		i++
	}
	var wl, gl string
	if i < len(w) {
		wl = w[i]
	}
	if i < len(g) {
		gl = g[i]
	}
	var b strings.Builder
	for j := max(0, i-3); j < i; j++ {
		fmt.Fprintf(&b, "  %4d  %s\n", j+1, cut(w[j], 0))
	}
	at := 0
	for at < len(wl) && at < len(gl) && wl[at] == gl[at] {
		at++
	}
	if at > 0 {
		fmt.Fprintf(&b, "        (line %d differs at character %d)\n", i+1, at+1)
	}
	fmt.Fprintf(&b, "- %4d  %s\n", i+1, cut(wl, at))
	fmt.Fprintf(&b, "+ %4d  %s\n", i+1, cut(gl, at))
	return b.String()
}

// cut returns the part of a line around byte at, at most 200 bytes.
func cut(line string, at int) string {
	const width = 200
	if len(line) <= width {
		return line
	}
	from := max(0, at-width/2)
	to := min(len(line), from+width)
	out := line[from:to]
	if from > 0 {
		out = "…" + out
	}
	if to < len(line) {
		out += "…"
	}
	return out
}

func randomHex() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
