// Package e2e runs den end to end, through its HTTP API, on scripted
// turns. Each case is a turn, the replies a model gives it and the
// results of its tool calls, and its golden file is what den did with it:
// what it sent the model gateway on each model call, the calls it sent
// the caller, how it answered the controls, and the turn's result.
//
// den runs on its own, with every setting at its default,
// MODEL_BASE_URL set to the Gateway followed by /v1, SKILLS_ORIGINS,
// ATTACHMENT_ORIGINS and WORKSPACE_ORIGINS to the Gateway's origin,
// which serves the skills' bundles, the files the caller attaches and
// the workspaces, EGRESS on, and EGRESS_UPSTREAM to the Gateway's
// host:port, which answers as every host the egress proxy lets through.
// The harness section of the system prompt states some settings, such as
// the workspace's size, so another value changes what the model reads and
// fails the cases.
//
// go test ./e2e -update rewrites the golden files. A change to what den
// sends the model changes them in the same commit.
package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/den-agent/den"
	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/client"
	"github.com/den-agent/den/plugin"
	"github.com/den-agent/den/skills"
	"github.com/den-agent/den/telemetry"
	"github.com/den-agent/den/workspace"
)

// The model and gateway key every case's turn names. The golden files
// show that the harness passes both to the gateway.
const (
	Model    = "e2e"
	ModelKey = "e2e-key"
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
	// Next are later turns in the same conversation, sent one after
	// another, each once the turn before it has ended.
	Next []Next `json:"next,omitempty"`
	// Skills are the turn's skills, in order. The runner bundles each one,
	// names it in the turn by its digest, and gives the runtime its URL at
	// the Gateway when it asks. A runtime keeps the bundles it has, so
	// whether it asks for one is not part of the outcome.
	Skills []Skill `json:"skills,omitempty"`
	// Plugins are the turn's plugins, in order: each one's files as its
	// bundle has them, its manifest (plugin.ManifestPath) among them. The
	// runner packs each one, names it in the turn by its digest with the
	// skills its manifest lists, and gives the runtime its URL at the
	// Gateway when it asks, as for a skill.
	Plugins []Skill `json:"plugins,omitempty"`
	// Attachments are the files the user attached to the turn. The
	// runner serves each at the Gateway and gives the turn its URL and
	// digest.
	Attachments []File `json:"attachments,omitempty"`
	// Workspace is how the runner gives each turn its workspace: by
	// default, the version the turn before saved (none for the first)
	// and a new one to save, at the Gateway. "missing" names, for the
	// first turn, a version that was never saved; "unsaved" gives no
	// version to save, so every turn starts empty.
	Workspace string `json:"workspace,omitempty"`
}

// File is a file the caller attaches: its name and its content.
type File struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// Next is a later turn: its history is the turn before's, with the
// messages that turn stored and then Add, as a caller keeps it. It has its
// own replies and call results, and the first turn's instructions,
// sources and skills.
type Next struct {
	Add     []agent.Message `json:"add"`
	Replies []Reply         `json:"replies"`
	Results []CallResult    `json:"results,omitempty"`
	Compact *api.Compact    `json:"compact,omitempty"` // the turn's api.TurnRequest.Compact, which is not the turn before's
	Aside   *api.Aside      `json:"aside,omitempty"`   // the turn's api.TurnRequest.Aside, which is not the turn before's
}

// Skill is a skill's files, by path in its directory.
type Skill struct {
	Name  string            `json:"name"`
	Files map[string]string `json:"files"`
}

// CallResult is the result the caller gives one call. Its attachments
// are served at the Gateway, as the turn's are.
type CallResult struct {
	Output      json.RawMessage `json:"output,omitempty"`
	Error       string          `json:"error,omitempty"`
	Pending     bool            `json:"pending,omitempty"`
	Declined    *api.Declined   `json:"declined,omitempty"`
	Awaiting    bool            `json:"awaiting,omitempty"`
	Attachments []File          `json:"attachments,omitempty"`
	Secrets     []api.Secret    `json:"secrets,omitempty"`
}

// Outcome is what den did with a case: what it sent the model
// gateway on each model call, the calls it sent the caller, how it
// answered the controls, and the turn's result.
type Outcome struct {
	ModelRequests []Request        `json:"model_requests"`
	Calls         []Call           `json:"calls,omitempty"`
	Controls      []ControlOutcome `json:"controls,omitempty"`
	Results       []Result         `json:"results"` // one for each turn that ended
	Events        [][]Event        `json:"events"`  // each turn's stream, but its calls and result
}

// Event is one of the agent's events of a turn's stream (agent.Event),
// without Err, which is meant for logs, and with a step's messages
// counted, since the turn's result holds them.
type Event struct {
	Type       string `json:"type"`
	Delta      string `json:"delta,omitempty"`
	ToolCallID string `json:"tool_call_id,omitempty"`
	Tool       string `json:"tool,omitempty"`
	Input      string `json:"input,omitempty"`
	Output     string `json:"output,omitempty"`
	IsError    bool   `json:"is_error,omitempty"`
	Messages   int    `json:"messages,omitempty"`
}

// ControlOutcome is how the runtime answered a control: Refused is the
// refusal's code, "" when it took the control, and Answer an aside's
// answer.
type ControlOutcome struct {
	Action  string `json:"action"`
	Refused string `json:"refused,omitempty"`
	Answer  string `json:"answer,omitempty"` // an aside's
}

// Result is the turn's result. Whether it failed counts, and which
// skills were left out, but not the text of why, which is meant for
// people and logs and may be reworded.
type Result struct {
	Stop       string      `json:"stop,omitempty"`
	Failed     bool        `json:"failed,omitempty"`
	Messages   any         `json:"messages"` // as stored, for the next turn's history
	Usage      agent.Usage `json:"usage"`
	SkillsLeft []string    `json:"skills_left_out,omitempty"`
	Egress     []Egress    `json:"egress,omitempty"`
	// Workspace is how the turn's workspace was restored ("from" for a
	// version restored, whether from a copy den kept or fetched)
	// and the version it was saved as.
	Workspace *Workspace `json:"workspace,omitempty"`
	Aside     string     `json:"aside,omitempty"` // a turn with aside: its answer
}

// Workspace is a turn's api.WorkspaceResult, without what depends on
// how den caches and packs.
type Workspace struct {
	Restored string `json:"restored"`
	Version  string `json:"version,omitempty"`
}

// workspaceOf is a turn's workspace result as the outcome holds it.
func workspaceOf(w *api.WorkspaceResult) *Workspace {
	if w == nil {
		return nil
	}
	out := &Workspace{Restored: w.Restored, Version: w.Version}
	if w.Restored == api.WorkspaceLocal || w.Restored == api.WorkspaceDownload {
		out.Restored = "from"
	}
	return out
}

// workspaceFor is turn n's workspace (from 0) in case c's conversation.
func (g *Gateway) workspaceFor(c Case, conversation string, n int) *api.Workspace {
	v := func(i int) *api.WorkspaceVersion {
		name := fmt.Sprintf("v%d", i)
		return &api.WorkspaceVersion{Version: name, URL: g.workspaceURL(conversation, name)}
	}
	ws := &api.Workspace{}
	switch c.Workspace {
	case "unsaved":
		return ws
	case "missing":
		if n == 0 {
			ws.From = v(0) // never saved
		}
	default: // saved after every turn
	}
	if n > 0 {
		ws.From = v(n)
	}
	ws.To = v(n + 1)
	return ws
}

// Egress is a host the turn's commands reached or tried to, without the
// bytes, which depend on each client's and proxy's headers.
type Egress struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Verdict     string `json:"verdict"`
	Connections int    `json:"connections"`
}

// Call is a call to one of the turn's tools, as the caller received it.
type Call struct {
	Source string `json:"source"`
	Tool   string `json:"tool"`
	Input  any    `json:"input"`
	// ToolCallID is the tool call whose command made the call (R-CALL-16).
	ToolCallID string `json:"tool_call_id,omitempty"`
	// Files are what the caller downloaded for the input's workspace
	// files, by field: a file's sha256, or a directory's files and the
	// sha256 of each. A directory's own size and digest are left out of
	// Input, since they depend on the zstd encoder.
	Files map[string]any `json:"files,omitempty"`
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
// and returns what den did. A turn that fails returns what it did
// before it failed, and the error.
func Run(ctx context.Context, target string, g *Gateway, c Case) (out Outcome, err error) {
	ctx, span := telemetry.Start(ctx, "e2e "+c.Name)
	defer func() { telemetry.End(span, err) }()
	turn := c.Turn
	turn.ConversationID = "e2e-" + c.Name + "-" + randomHex()
	turn.TurnID = "turn-" + randomHex()
	turn.Model, turn.ModelKey = Model, ModelKey
	urls := map[string]string{}
	for _, sk := range c.Skills {
		ref, bundle, serr := makeSkill(sk)
		if serr != nil {
			return out, fmt.Errorf("skill %s: %w", sk.Name, serr)
		}
		turn.Skills = append(turn.Skills, ref)
		urls[ref.Digest] = g.addBundle(ref.Digest, bundle)
	}
	for _, p := range c.Plugins {
		ref, bundle, perr := makePlugin(p)
		if perr != nil {
			return out, fmt.Errorf("plugin %s: %w", p.Name, perr)
		}
		turn.Plugins = append(turn.Plugins, ref)
		urls[ref.Digest] = g.addBundle(ref.Digest, bundle)
	}
	turn.Attachments = g.attach(c.Attachments)
	turn.Workspace = g.workspaceFor(c, turn.ConversationID, 0)
	cl := &client.Client{URL: target, HTTP: &http.Client{Transport: telemetry.Transport(nil)}}

	// client.Start sends the sources it is given, with their handlers, so
	// the case's sources go to it instead of in the turn.
	calls := &caller{results: c.Results, g: g}
	sources := make([]*client.Source, 0, len(turn.Sources))
	for _, s := range turn.Sources {
		tools := make([]client.Tool, 0, len(s.Tools))
		for _, t := range s.Tools {
			tools = append(tools, client.Tool{Spec: t, Run: calls.handler(s.Name, t.Name)})
		}
		sources = append(sources, client.NewSource(s.Name, tools...))
	}
	turn.Sources = nil
	if len(turn.Skills) > 0 {
		sources = append(sources, client.SkillURLs(func(_ context.Context, sk api.Skill) (string, error) {
			return urls[sk.Digest], nil
		}))
	}
	if len(turn.Plugins) > 0 {
		sources = append(sources, client.PluginURLs(func(_ context.Context, p api.Plugin) (string, error) {
			return urls[p.Digest], nil
		}))
	}
	if turn.MemoryTool {
		run := calls.handler(api.MemorySource, api.MemoryTool)
		sources = append(sources, client.NewMemory(func(ctx context.Context, u api.MemoryUpdate) (api.MemoryUpdated, error) {
			in, _ := json.Marshal(u)
			res, rerr := run(ctx, in)
			var out api.MemoryUpdated
			if rerr == nil {
				rerr = json.Unmarshal(res.JSON, &out)
			}
			return out, rerr
		}))
	}

	if turn.Egress != nil && turn.Egress.Ask {
		run := calls.handler(api.EgressSource, api.EgressAskTool)
		sources = append(sources, client.Egress(func(ctx context.Context, a api.EgressAsk) error {
			in, _ := json.Marshal(a)
			_, rerr := run(ctx, in)
			return rerr
		}))
	}

	if turn.Guard != nil {
		run := calls.handler(api.GuardSource, api.GuardCheckTool)
		sources = append(sources, client.Guard(func(ctx context.Context, text string) (api.GuardAnswer, error) {
			in, _ := json.Marshal(api.GuardCheck{Text: text})
			res, rerr := run(ctx, in)
			var out api.GuardAnswer
			if rerr == nil && len(res.JSON) > 0 {
				rerr = json.Unmarshal(res.JSON, &out)
			}
			return out, rerr
		}))
	}

	var (
		mu       sync.Mutex
		controls []ControlOutcome
		failures []error
	)
	control := func(ctx context.Context, ctl Control) (taken bool) {
		id := turn.TurnID
		if ctl.OtherTurn {
			id = "turn-" + randomHex()
		}
		var cerr error
		var answer string
		switch ctl.Action {
		case api.ActionAside:
			var a api.AsideAnswer
			a, cerr = cl.Aside(ctx, turn.ConversationID, id, ctl.Content)
			answer = a.Answer
			if cerr == nil && a.Error != "" {
				cerr = errors.New(a.Error)
			}
		case api.ActionPause:
			cerr = cl.Pause(ctx, turn.ConversationID, id)
		case api.ActionStop:
			cerr = cl.Stop(ctx, turn.ConversationID, id)
		case api.ActionSteer:
			cerr = cl.Steer(ctx, turn.ConversationID, id, client.Message{
				Content: ctl.Content, Context: ctl.Context, Skills: ctl.Skills, Attachments: g.attach(ctl.Attachments), Meta: ctl.Meta,
				Decisions: ctl.Decisions,
			})
		case "turn":
			again := turn
			again.TurnID = id
			var stream *client.Stream
			if stream, cerr = cl.Start(ctx, again, sources...); cerr == nil {
				stream.Close() // taken while another turn runs: the outcome shows it
			}
		default:
			cerr = errors.New("the case names no such control")
		}
		o := ControlOutcome{Action: ctl.Action, Refused: refusal(cerr), Answer: answer}
		if o.Refused != "" {
			cerr = nil
		}
		mu.Lock()
		defer mu.Unlock()
		controls = append(controls, o)
		if cerr != nil {
			failures = append(failures, fmt.Errorf("%s: %w", ctl.Action, cerr))
		}
		return o.Refused == "" && cerr == nil
	}
	g.reset()
	g.script(c.Replies, control)
	defer func() {
		out.ModelRequests, out.Calls = g.recorded(), calls.received
		mu.Lock()
		out.Controls = controls
		err = errors.Join(append([]error{err}, failures...)...)
		mu.Unlock()
	}()

	for i := 0; ; i++ {
		res, events, err := runTurn(ctx, cl, turn, sources)
		out.Events = append(out.Events, events)
		if err != nil {
			return out, err
		}
		var msgs any
		if err := remarshal(res.Messages, &msgs); err != nil {
			return out, err
		}
		if err := takeHarness(msgs); err != nil {
			return out, err
		}
		out.Results = append(out.Results, Result{
			Stop: res.Stop, Failed: res.Error != "", Messages: msgs, Usage: res.Usage,
			SkillsLeft: slices.Sorted(maps.Keys(res.SkillErrors)), Egress: egressOf(res.Egress),
			Workspace: workspaceOf(res.Workspace), Aside: res.Aside,
		})
		if i == len(c.Next) {
			return out, nil
		}
		next := c.Next[i]
		turn.History = slices.Concat(turn.History, res.Messages, next.Add)
		turn.TurnID = "turn-" + randomHex()
		turn.Compact, turn.Aside = next.Compact, next.Aside
		turn.Workspace = g.workspaceFor(c, turn.ConversationID, i+1)
		g.script(next.Replies, control)
		calls.mu.Lock()
		calls.results, calls.offset = next.Results, len(calls.received)
		calls.mu.Unlock()
	}
}

// egressOf is a turn's egress, without the bytes.
func egressOf(uses []api.EgressUse) []Egress {
	out := make([]Egress, 0, len(uses))
	for _, u := range uses {
		out = append(out, Egress{Host: u.Host, Port: u.Port, Verdict: u.Verdict, Connections: u.Connections})
	}
	return out
}

// takeHarness checks that every assistant message of a turn's result
// names the harness version these cases are (den.Version), and takes
// the field out: the version is a hash of the golden files, so they cannot
// hold it.
func takeHarness(msgs any) error {
	list, _ := msgs.([]any)
	for i, m := range list {
		msg, _ := m.(map[string]any)
		if msg["role"] != string(agent.RoleAssistant) {
			continue
		}
		if got := msg["harness"]; got != den.Version {
			return fmt.Errorf("message %d: harness is %v, want %s, the version of these cases", i, got, den.Version)
		}
		delete(msg, "harness")
	}
	return nil
}

// refusal returns the code of the refusal err is, or "". The client turns
// the codes busy and no_turn into errors of their own.
func refusal(err error) string {
	switch {
	case errors.Is(err, client.ErrBusy):
		return api.CodeBusy
	case errors.Is(err, client.ErrNoTurn):
		return api.CodeNoTurn
	}
	if r, ok := errors.AsType[*client.RefusalError](err); ok {
		return r.Code
	}
	return ""
}

// runTurn sends one turn and reads its stream to its result.
func runTurn(ctx context.Context, cl *client.Client, turn api.TurnRequest, sources []*client.Source) (api.TurnResult, []Event, error) {
	stream, err := cl.Start(ctx, turn, sources...)
	if err != nil {
		return api.TurnResult{}, nil, err
	}
	defer stream.Close()
	events := []Event{}
	for e := range stream.Events() {
		events = append(events, Event{
			Type: e.Type, Delta: e.Delta, ToolCallID: e.ToolCallID, Tool: e.Tool,
			Input: e.Input, Output: e.Output, IsError: e.IsError, Messages: len(e.Messages),
		})
	}
	res, err := stream.Result()
	return res, events, err
}

// makeSkill writes a skill's files to a directory of its own and bundles
// it as a caller does.
func makeSkill(sk Skill) (api.Skill, []byte, error) {
	dir, err := os.MkdirTemp("", "e2e-skill-")
	if err != nil {
		return api.Skill{}, nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	for p, content := range sk.Files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err = os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return api.Skill{}, nil, err
		}
		if err = os.WriteFile(full, []byte(content), 0o755); err != nil { // 0755: a skill's scripts run in the sandbox
			return api.Skill{}, nil, err
		}
	}
	var b bytes.Buffer
	digest, err := skills.Bundle(dir, &b)
	if err != nil {
		return api.Skill{}, nil, err
	}
	read, err := skills.Read(dir)
	if err != nil {
		return api.Skill{}, nil, err
	}
	ref := read.Ref(digest)
	ref.Name = sk.Name // group:name
	return ref, b.Bytes(), nil
}

// makePlugin writes a plugin's files, its bundle as they are, to a
// directory of its own and packs it as plugin.Pack does, and names it in
// the turn with the skills its manifest lists.
func makePlugin(p Skill) (api.Plugin, []byte, error) {
	dir, err := os.MkdirTemp("", "e2e-plugin-")
	if err != nil {
		return api.Plugin{}, nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	for rel, content := range p.Files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err = os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return api.Plugin{}, nil, err
		}
		if err = os.WriteFile(full, []byte(content), 0o755); err != nil { // 0755: a plugin's scripts run in the sandbox
			return api.Plugin{}, nil, err
		}
	}
	m, err := plugin.ReadBundle(dir)
	if err != nil {
		return api.Plugin{}, nil, err
	}
	var b bytes.Buffer
	h := sha256.New()
	if err = workspace.PackStable(dir, io.MultiWriter(&b, h), plugin.MaxBundle); err != nil {
		return api.Plugin{}, nil, err
	}
	ref := api.Plugin{Name: p.Name, Digest: "sha256:" + hex.EncodeToString(h.Sum(nil))}
	for _, s := range m.Skills {
		ref.Skills = append(ref.Skills, api.PluginSkill{Name: s.Name, When: s.When, Requires: s.Requires})
	}
	return ref, b.Bytes(), nil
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
	results  []CallResult // the current turn's
	offset   int          // the calls received before the current turn
	received []Call
	g        *Gateway // serves the results' attachments
}

func (c *caller) handler(src, tool string) func(context.Context, json.RawMessage) (client.Result, error) {
	return func(ctx context.Context, input json.RawMessage) (client.Result, error) {
		var in any
		if err := json.Unmarshal(input, &in); err != nil {
			in = string(input)
		}
		got, ferr := download(ctx, in)
		if ferr != nil {
			return client.Result{}, ferr
		}
		c.mu.Lock()
		n := len(c.received) - c.offset
		c.received = append(c.received, Call{Source: src, Tool: tool, Input: in, ToolCallID: client.CallOf(ctx).ToolCallID, Files: got})
		results := c.results
		c.mu.Unlock()
		if n >= len(results) {
			return client.Result{}, fmt.Errorf("e2e: the turn scripts %d call results, and this is call %d", len(results), n+1)
		}
		r := results[n]
		if r.Declined != nil {
			return client.Result{}, client.Declined(r.Declined.Reason)
		}
		if r.Error != "" {
			return client.Result{}, errors.New(r.Error)
		}
		return client.Result{JSON: r.Output, Pending: r.Pending, Awaiting: r.Awaiting, Attachments: c.g.attach(r.Attachments), Secrets: r.Secrets}, nil
	}
}

// download fetches each workspace file a call's input gives, as a caller
// would, and records what came: a file's sha256, or a directory's files
// with the sha256 of each. It clears a directory's size and digest in in,
// which depend on the zstd encoder.
func download(ctx context.Context, in any) (map[string]any, error) {
	obj, _ := in.(map[string]any)
	out := map[string]any{}
	for name, v := range obj {
		m, ok := v.(map[string]any)
		if !ok || m["file"] == nil || m["type"] == nil || m["digest"] == nil {
			continue
		}
		data, _ := json.Marshal(m)
		var f client.File
		if err := json.Unmarshal(data, &f); err != nil {
			continue
		}
		r, err := f.Open(ctx)
		if err != nil {
			return nil, fmt.Errorf("e2e: download %s: %w", name, err)
		}
		if !f.IsDir() {
			body, rerr := io.ReadAll(r)
			_ = r.Close()
			if rerr != nil {
				return nil, fmt.Errorf("e2e: download %s: %w", name, rerr)
			}
			out[name] = sha(body)
			continue
		}
		dir, err := os.MkdirTemp("", "e2e-file-")
		if err != nil {
			return nil, err
		}
		err = workspace.Extract(r, dir, workspace.Limits{})
		_ = r.Close()
		if err != nil {
			_ = os.RemoveAll(dir)
			return nil, fmt.Errorf("e2e: unpack %s: %w", name, err)
		}
		files := map[string]any{}
		root, err := os.OpenRoot(dir)
		if err == nil {
			err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				body, err := fs.ReadFile(root.FS(), p)
				if err != nil {
					return err
				}
				files[p] = sha(body)
				return nil
			})
			_ = root.Close()
		}
		_ = os.RemoveAll(dir)
		if err != nil {
			return nil, err
		}
		out[name] = files
		m["size"], m["digest"] = 0, ""
	}
	return out, nil
}

func sha(b []byte) string {
	h := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(h[:])
}

// Encode is the form of a golden file: the outcome as indented JSON, with
// object keys sorted, so that the same JSON in another order encodes
// the same.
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

// Check compares what den did with c with c's golden file. It
// returns nil when they are the same, and otherwise an error that shows
// where they first differ.
func Check(c Case, got Outcome) error {
	want, err := files.ReadFile(GoldenPath(c))
	if err != nil {
		return fmt.Errorf("%s: no golden file (den writes it: go test ./e2e -update)", c.Name)
	}
	data, err := Encode(got)
	if err != nil {
		return err
	}
	if bytes.Equal(want, data) {
		return nil
	}
	return fmt.Errorf("%s: what den did differs from %s\n%s", c.Name, GoldenPath(c), diff(string(want), string(data)))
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
