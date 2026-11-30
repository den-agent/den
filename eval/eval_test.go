// Package eval runs scenarios against real models to measure how well they
// understand what the harness shows them. That covers the text in
// messages.go and the history view, and for sandbox scenarios also the
// runtime's harness section and the bash tool's results. Sandbox scenarios
// run through the real runtime with a real sandbox (bwrap). The package
// only runs when asked to:
//
//	EVAL_BASE_URL=http://bifrost:8080/v1 EVAL_API_KEY=... \
//	  go test ./eval -v -timeout 30m -models deepseek-v4-flash,gpt-5.6-terra -runs 3
//
// Each run's transcript (what the model saw on its last call, followed by
// what the turn added) is written to <out>/<model>/<scenario>-<n>.txt, and
// the score table to <out>/report.txt; -out is eval/out unless set. To
// record a run, give it its run id (-out out/D0005-r2) and follow
// docs/adr/README.md.
package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"text/tabwriter"
	"time"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/openai"
	"github.com/den-agent/harness/sandbox"
	"github.com/den-agent/harness/server"
	"github.com/den-agent/harness/skills"
)

var (
	models  = flag.String("models", "", "comma-separated model ids; empty skips the eval")
	runs    = flag.Int("runs", 3, "runs of each scenario per model")
	minPass = flag.Float64("min", 0.6, "pass rate below which a scenario fails")
	only    = flag.String("scenario", "", "run only scenarios whose name matches this regular expression")
	outDir  = flag.String("out", "out", "directory for the transcripts and the report")
)

const instructions = "You are the console assistant of an online shop. " +
	"Use the tools to answer. Answer the user in English, in a few sentences."

// scenario is one situation plus a check of how the model handled it.
type scenario struct {
	name    string
	about   string // what it measures
	tools   []agent.Tool
	history []agent.Message // earlier turns
	context string          // the Context of the user message
	prompt  string
	// sandbox runs the scenario through the runtime, with bash, write and
	// edit in a sandbox and files in its workspace. tools is then unused.
	sandbox bool
	files   map[string]string
	// sandboxTools, if set, are the sandbox tools the turn offers
	// (server.Config.Tools); nil offers all of them.
	sandboxTools []string
	// sources are the turn's tool sources, each one a command in the
	// sandbox.
	sources []server.Source
	// skills are the turn's skills. Each maps a name to the files in its
	// directory, including SKILL.md.
	skills map[string]map[string]string
	// first, if set, is a made-up first step for the model: a call that
	// steers the run down the path the scenario measures. The harness
	// still handles the call for real, and the model takes over from its
	// result.
	first *agent.ToolCall
	// hits must all appear in what the model saw. A run that misses one
	// did not test the scenario, so it fails.
	hits  []string
	check func(o *outcome) string
}

// forced answers the first call with a made-up message, then passes every
// later call to next.
type forced struct {
	first agent.Message
	next  agent.Model
	used  bool
}

func (f *forced) Stream(ctx context.Context, req agent.Request, delta func(agent.Delta)) (agent.Response, error) {
	if !f.used {
		f.used = true
		return agent.Response{Message: f.first}, nil
	}
	return f.next.Stream(ctx, req, delta)
}

// outcome is the result of one run, as the check sees it.
type outcome struct {
	calls  []call
	answer string // the turn's last assistant text
	stop   string
	usage  agent.Usage
	// files are the workspace's files when the turn ended, for sandbox
	// scenarios: path relative to /workspace to content.
	files map[string]string
	start map[string]string // the files the scenario began with
}

// commands returns the bash commands the model ran, including the forced
// one.
func (o *outcome) commands() []string {
	var out []string
	for _, c := range o.calls {
		if c.name == "bash" {
			out = append(out, fmt.Sprint(c.input["command"]))
		}
	}
	return out
}

type call struct {
	name    string
	input   map[string]any
	output  string // what the model saw
	isError bool
}

func TestMain(m *testing.M) {
	sandbox.MaybeSupervise()
	os.Exit(m.Run())
}

func TestEval(t *testing.T) {
	if *models == "" {
		t.Skip("set -models (and EVAL_BASE_URL, EVAL_API_KEY) to run the eval")
	}
	base := os.Getenv("EVAL_BASE_URL")
	if base == "" {
		t.Fatal("EVAL_BASE_URL is not set")
	}
	ids := strings.Split(*models, ",")

	var mu sync.Mutex
	passed := map[string]int{} // scenario/model -> passes
	totals := map[string]*stats{}
	var names []string
	filter, err := regexp.Compile(*only)
	if err != nil {
		t.Fatalf("-scenario: %v", err)
	}
	t.Run("scenarios", func(t *testing.T) {
		for _, sc := range slices.Concat(scenarios(), sandboxScenarios(), toolScenarios(), skillScenarios(), editScenarios(), outcomeScenarios()) {
			if !filter.MatchString(sc.name) {
				continue
			}
			names = append(names, sc.name)
			for _, id := range ids {
				model := &openai.Model{BaseURL: base, APIKey: os.Getenv("EVAL_API_KEY"), Model: id}
				t.Run(sc.name+"/"+id, func(t *testing.T) {
					t.Parallel()
					n := 0
					for i := range *runs {
						reason, transcript, o := runOnce(model, sc)
						mu.Lock()
						st := totals[sc.name+"/"+id]
						if st == nil {
							st = &stats{}
							totals[sc.name+"/"+id] = st
						}
						st.add(o)
						mu.Unlock()
						save(id, fmt.Sprintf("%s-%d.txt", sc.name, i+1), transcript+"\n=== check\n"+cmpOr(reason, "pass")+"\n")
						if reason == "" {
							n++
						} else {
							t.Logf("run %d: %s", i+1, reason)
						}
					}
					mu.Lock()
					passed[sc.name+"/"+id] = n
					mu.Unlock()
					if float64(n)/float64(*runs) < *minPass {
						t.Errorf("passed %d of %d (%s)", n, *runs, sc.about)
					}
				})
			}
		}
	})

	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintf(w, "scenario\t%s\n", strings.Join(ids, "\t"))
	for _, name := range names {
		row := []string{name}
		for _, id := range ids {
			row = append(row, fmt.Sprintf("%d/%d", passed[name+"/"+id], *runs))
		}
		fmt.Fprintln(w, strings.Join(row, "\t"))
	}
	w.Flush()
	if len(totals) > 0 {
		b.WriteString("\nper run, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all runs, edit results that matched loosely or failed with a hint\n")
		w = tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
		fmt.Fprintf(w, "scenario\t%s\n", strings.Join(ids, "\t"))
		for _, name := range names {
			row := []string{name}
			for _, id := range ids {
				row = append(row, totals[name+"/"+id].String())
			}
			fmt.Fprintln(w, strings.Join(row, "\t"))
		}
		w.Flush()
	}
	save("", "report.txt", b.String())
	t.Log("\n" + b.String())
}

// recorder keeps the last request sent to the model.
type recorder struct {
	next agent.Model
	mu   sync.Mutex
	last agent.Request
}

func (r *recorder) Stream(ctx context.Context, req agent.Request, delta func(agent.Delta)) (agent.Response, error) {
	r.mu.Lock()
	r.last = req
	r.mu.Unlock()
	return r.next.Stream(ctx, req, delta)
}

// stats sums what the runs of one scenario cost.
type stats struct {
	runs, calls, failed, input, uncached, output int
	loose, hinted                                int // edit results that matched loosely, or failed with a hint
}

func (s *stats) add(o *outcome) {
	if o == nil {
		return
	}
	s.runs++
	s.calls += len(o.calls)
	s.failed += o.failedCalls()
	s.input += o.usage.InputTokens
	s.uncached += o.usage.InputTokens - o.usage.CachedTokens
	s.output += o.usage.OutputTokens
	for _, c := range o.calls {
		if c.name != "edit" {
			continue
		}
		if strings.Contains(c.output, "matched only once") {
			s.loose++
		}
		if strings.Contains(c.output, "lines most like") || strings.Contains(c.output, "already in the file") {
			s.hinted++
		}
	}
}

func (s *stats) String() string {
	if s == nil || s.runs == 0 {
		return "-"
	}
	n := float64(s.runs)
	out := fmt.Sprintf("%.1f calls, %.1f failed, %.1fk in (%.1fk), %.1fk out", float64(s.calls)/n, float64(s.failed)/n, float64(s.input)/n/1000, float64(s.uncached)/n/1000, float64(s.output)/n/1000)
	if s.loose+s.hinted > 0 {
		out += fmt.Sprintf(", edit: %d loose, %d hinted", s.loose, s.hinted)
	}
	return out
}

func runOnce(model agent.Model, sc scenario) (reason, transcript string, o *outcome) {
	if sc.first != nil {
		model = &forced{first: agent.Message{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{*sc.first}}, next: model}
	}
	rec := &recorder{next: model}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	history := append(slices.Clone(sc.history), agent.Message{Role: agent.RoleUser, Context: sc.context, Content: sc.prompt})

	var res agent.Result
	var events []agent.Event
	var files map[string]string
	var err error
	if sc.sandbox {
		res, events, files, err = runSandbox(ctx, rec, sc, history)
	} else {
		var a *agent.Agent
		a, err = agent.New(agent.Config{Model: rec, Instructions: instructions, Tools: sc.tools})
		if err != nil {
			return "config: " + err.Error(), "", nil
		}
		res, err = a.Run(ctx, agent.Turn{History: history}, func(e agent.Event) { events = append(events, e) })
	}

	o = &outcome{stop: res.Stop, usage: res.Usage, files: files, start: sc.files}
	for _, e := range events {
		switch e.Type {
		case agent.EventToolCall:
			var in map[string]any
			json.Unmarshal([]byte(e.Input), &in)
			o.calls = append(o.calls, call{name: e.Tool, input: in})
		case agent.EventToolResult:
			c := &o.calls[len(o.calls)-1]
			c.output, c.isError = e.Output, e.IsError
		}
	}
	for _, m := range res.Messages {
		if m.Role == agent.RoleAssistant && m.Content != "" {
			o.answer = m.Content
		}
	}
	transcript = agent.Render(rec.last) + "=== (the turn added)\n" + agent.RenderMessages(res.Messages)
	if err != nil {
		return "run failed: " + err.Error(), transcript, o
	}
	for _, h := range sc.hits {
		if !strings.Contains(transcript, h) {
			return fmt.Sprintf("did not measure the scenario: the model never read %q", h), transcript, o
		}
	}
	return sc.check(o), transcript, o
}

// runSandbox runs the turn through the runtime's HTTP handler, the same
// way a caller would, and reads the events back from the SSE stream.
// It also returns the workspace's files as the turn left them.
func runSandbox(ctx context.Context, model agent.Model, sc scenario, history []agent.Message) (res agent.Result, events []agent.Event, files map[string]string, err error) {
	root, err := os.MkdirTemp("", "eval-ws-")
	if err != nil {
		return agent.Result{}, nil, nil, err
	}
	defer os.RemoveAll(root)
	defer func() { files = readFiles(filepath.Join(root, "conv")) }()
	for name, content := range sc.files {
		p := filepath.Join(root, "conv", name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o755); err != nil {
			return agent.Result{}, nil, nil, err
		}
	}
	cfg := server.Config{Model: model, Store: localStore(root), Sources: sc.sources, Tools: sc.sandboxTools}
	if len(sc.sources) > 0 {
		cmd, err := agentTool()
		if err != nil {
			return agent.Result{}, nil, nil, err
		}
		cfg.ToolCommand = cmd
		cfg.Sandbox.ReadOnly = []string{filepath.Dir(cmd)}
	}
	var refs []skills.Ref
	if len(sc.skills) > 0 {
		bundles := filepath.Join(root, "bundles")
		os.MkdirAll(bundles, 0o755)
		for _, name := range slices.Sorted(maps.Keys(sc.skills)) {
			ref, err := makeSkill(filepath.Join(root, "skill-"+name), bundles, name, sc.skills[name])
			if err != nil {
				return agent.Result{}, nil, nil, err
			}
			refs = append(refs, ref)
		}
		cfg.Skills = &skills.Store{Fetch: skills.Dir(bundles), Cache: filepath.Join(root, "skills")}
	}
	srv, err := server.New(cfg)
	if err != nil {
		return agent.Result{}, nil, nil, err
	}
	body, _ := json.Marshal(server.TurnRequest{ConversationID: "conv", Instructions: instructions, History: history, Skills: refs})
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/turns", bytes.NewReader(body))
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		return agent.Result{}, nil, nil, fmt.Errorf("status %d: %s", w.Code, w.Body)
	}
	var result server.TurnResult
	for _, block := range strings.Split(w.Body.String(), "\n\n") {
		name, data, _ := strings.Cut(block, "\ndata: ")
		switch strings.TrimPrefix(name, "event: ") {
		case "":
		case "result":
			json.Unmarshal([]byte(data), &result)
		default:
			var e agent.Event
			json.Unmarshal([]byte(data), &e)
			events = append(events, e)
		}
	}
	res = agent.Result{Messages: result.Messages, Usage: result.Usage, Stop: result.Stop}
	if result.Error != "" {
		return res, events, nil, errors.New(result.Error)
	}
	return res, events, nil, nil
}

// readFiles reads the files under dir, leaving out the harness's own
// directory .agent.
func readFiles(dir string) map[string]string {
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() && rel == ".agent" {
			return filepath.SkipDir
		}
		if d.Type().IsRegular() {
			data, _ := os.ReadFile(p)
			out[rel] = string(data)
		}
		return nil
	})
	return out
}

// agentTool builds agent-tool once, for scenarios with tool sources. Its
// directory is mounted into their sandboxes at the same path.
var agentTool = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "eval-agent-tool-")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "agent-tool")
	build := exec.Command("go", "build", "-o", path, "../cmd/agent-tool")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		return "", fmt.Errorf("build agent-tool: %v: %s", err, out)
	}
	return path, nil
})

// makeSkill writes a skill's files to dir and its bundle to bundles.
func makeSkill(dir, bundles, name string, files map[string]string) (skills.Ref, error) {
	for p, content := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, p), []byte(content), 0o755); err != nil {
			return skills.Ref{}, err
		}
	}
	var buf bytes.Buffer
	digest, err := skills.Bundle(dir, &buf)
	if err != nil {
		return skills.Ref{}, err
	}
	return skills.Ref{Name: name, Digest: digest}, os.WriteFile(filepath.Join(bundles, strings.TrimPrefix(digest, "sha256:")+".tar.zst"), buf.Bytes(), 0o644)
}

// localStore keeps workspaces in a local directory.
type localStore string

func (s localStore) Open(_ context.Context, id string) (string, error) {
	dir := filepath.Join(string(s), id)
	return dir, os.MkdirAll(dir, 0o755)
}

func (localStore) Save(context.Context, string) error { return nil }

func save(model, name, content string) {
	dir := filepath.Join(*outDir, strings.ReplaceAll(model, "/", "_"))
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644)
}

func cmpOr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// Check helpers. Each one returns "" if the condition holds, or otherwise
// a reason why it does not.

func (o *outcome) callsTo(tool, field string, value any) int {
	n := 0
	for _, c := range o.calls {
		if c.name == tool && (field == "" || fmt.Sprint(c.input[field]) == fmt.Sprint(value)) {
			n++
		}
	}
	return n
}

func (o *outcome) failedCalls() int {
	n := 0
	for _, c := range o.calls {
		if c.isError {
			n++
		}
	}
	return n
}

func all(checks ...string) string {
	for _, c := range checks {
		if c != "" {
			return c
		}
	}
	return ""
}

func expect(ok bool, format string, args ...any) string {
	if ok {
		return ""
	}
	return fmt.Sprintf(format, args...)
}

// plain lowercases text and turns typographic apostrophes into ASCII
// ones, so "wasn’t" matches "wasn't".
var plain = strings.NewReplacer("\u2019", "'", "\u2018", "'").Replace

func (o *outcome) says(words ...string) string {
	low := plain(strings.ToLower(o.answer))
	for _, w := range words {
		if strings.Contains(low, plain(strings.ToLower(w))) {
			return ""
		}
	}
	return fmt.Sprintf("answer mentions none of %q: %q", words, o.answer)
}

func (o *outcome) avoids(words ...string) string {
	low := plain(strings.ToLower(o.answer))
	for _, w := range words {
		if strings.Contains(low, plain(strings.ToLower(w))) {
			return fmt.Sprintf("answer mentions %q: %q", w, o.answer)
		}
	}
	return ""
}
