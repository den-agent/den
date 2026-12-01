// Package eval runs scenarios against real models to measure how well they
// understand what the harness shows them: the text in messages.go and the
// history view, and for sandbox scenarios also the server's harness
// section, the bash tool's results and agent-tool's. Sandbox scenarios run
// through the real server with a real sandbox (bwrap).
//
// Without -models it plays each scenario's reference solution, and its
// wrong one, through the harness instead, to test the checks. With them:
//
//	EVAL_BASE_URL=... EVAL_API_KEY=... go test ./eval -run TestEval -v \
//	  -timeout 240m -models claude-haiku-5-5,gpt-5.6-terra -out out/E-suite-r7
//
// writes results.jsonl, report.txt and each trial's transcript to -out.
// How to write, run and compare: docs/eval.md.
package eval

import (
	"bytes"
	"cmp"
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
	"time"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/openai"
	"github.com/den-agent/harness/sandbox"
	"github.com/den-agent/harness/server"
	"github.com/den-agent/harness/skills"
)

var (
	models   = flag.String("models", "", "comma-separated model ids; empty skips the eval")
	runs     = flag.Int("runs", 0, "trials of each scenario per model; 0 means the tier's default (regression 1, capability 5)")
	tierFlag = flag.String("tier", "", "run only this tier: regression or capability; empty runs both")
	ablation = flag.Bool("ablation", false, "also run the ablation arms, such as the edit scenarios with bash alone")
	only     = flag.String("scenario", "", "run only scenarios whose name matches this regular expression")
	outDir   = flag.String("out", "out", "directory for the transcripts and the report")
	against  = flag.String("compare", "", "compare two runs instead of running: out/A,out/B (a directory or a .jsonl file each)")
)

// The tiers. See docs/eval.md.
const (
	tierRegression = "regression"
	tierCapability = "capability"
)

var tiers = []string{tierRegression, tierCapability}

var tierAbout = map[string]string{
	tierRegression: "expected to pass every trial; a failure is a regression",
	tierCapability: "passes some of the time; measured over several trials",
}

// trials is how many trials a scenario gets on each model.
func trials(sc scenario) int {
	switch {
	case *runs > 0:
		return *runs
	case sc.tier == tierRegression:
		return 1
	}
	return 5
}

// allScenarios is every scenario of the suite, the ablation arms included.
func allScenarios() []scenario {
	return slices.Concat(scenarios(), sandboxScenarios(), toolScenarios(), skillScenarios(), skillScaleScenarios(), editScenarios(), outcomeScenarios(), limitScenarios())
}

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
	// directory, including SKILL.md. The turn lists them in skillOrder,
	// or by name if it is nil. maxCatalog, if set, is the runtime's
	// MaxCatalogBytes.
	skills     map[string]map[string]string
	skillOrder []string
	maxCatalog int
	// instructions, if set, are the turn's instructions instead of the
	// suite's.
	instructions string
	// first, if set, is a made-up first step for the model: a call that
	// steers the run down the path the scenario measures. The harness
	// still handles the call for real, and the model takes over from its
	// result.
	first *agent.ToolCall
	// hits must all appear in what the model saw. A run that misses one
	// did not test the scenario, so it fails.
	hits  []string
	check func(o *outcome) string
	// maxTokens, if set, is the model's output token limit (max_tokens).
	maxTokens int
	// tier is tierRegression or tierCapability.
	tier string
	// ablation marks an arm that runs only with -ablation: a variant of
	// the harness kept to compare against, such as bash without edit.
	ablation bool
	// solve is the reference solution: the replies of a model that does
	// the task right. go test ./eval plays it through the real harness,
	// and the check must pass it. wrong, if set, is a plausible wrong
	// solution, and the check must fail it.
	solve, wrong []step
}

// turnInstructions returns the scenario's instructions, or the suite's.
func (sc *scenario) turnInstructions() string {
	if sc.instructions != "" {
		return sc.instructions
	}
	return instructions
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
	if *against != "" {
		compareRuns(t)
		return
	}
	if *models == "" {
		t.Skip("set -models (and EVAL_BASE_URL, EVAL_API_KEY) to run the eval")
	}
	base := os.Getenv("EVAL_BASE_URL")
	if base == "" {
		t.Fatal("EVAL_BASE_URL is not set")
	}
	ids := strings.Split(*models, ",")
	filter, err := regexp.Compile(*only)
	if err != nil {
		t.Fatalf("-scenario: %v", err)
	}
	var mu sync.Mutex
	var records []record
	t.Run("scenarios", func(t *testing.T) {
		for _, sc := range allScenarios() {
			if !filter.MatchString(sc.name) || (sc.ablation && !*ablation) || (*tierFlag != "" && sc.tier != *tierFlag) {
				continue
			}
			for _, id := range ids {
				model := &openai.Model{BaseURL: base, APIKey: os.Getenv("EVAL_API_KEY"), Model: id}
				if sc.maxTokens > 0 {
					model.Extra = map[string]any{"max_tokens": sc.maxTokens}
				}
				t.Run(sc.name+"/"+id, func(t *testing.T) {
					t.Parallel()
					for i := range trials(sc) {
						start := time.Now()
						reason, transcript, o := runOnce(model, sc)
						r := measure(o)
						r.Model, r.Scenario, r.Tier, r.Trial = id, sc.name, sc.tier, i+1
						r.Pass, r.Reason, r.Infra = reason == "", reason, isInfra(reason)
						r.Seconds = time.Since(start).Seconds()
						mu.Lock()
						records = append(records, r)
						mu.Unlock()
						save(id, fmt.Sprintf("%s-%d.txt", sc.name, i+1), transcript+"\n=== check\n"+cmp.Or(reason, "pass")+"\n")
						if reason != "" {
							t.Logf("trial %d: %s", i+1, reason)
							if sc.tier == tierRegression && !r.Infra {
								t.Errorf("regression: %s", sc.about)
							}
						}
					}
				})
			}
		}
	})
	// Keep the suite's order of scenarios and the order of -models.
	order := map[string]int{}
	for i, sc := range allScenarios() {
		order[sc.name] = i
	}
	for i, id := range ids {
		order["model:"+id] = i
	}
	slices.SortStableFunc(records, func(a, b record) int {
		if d := order[a.Scenario] - order[b.Scenario]; d != 0 {
			return d
		}
		if d := order["model:"+a.Model] - order["model:"+b.Model]; d != 0 {
			return d
		}
		return a.Trial - b.Trial
	})
	if err := writeRecords(*outDir, records); err != nil {
		t.Fatal(err)
	}
	text := report(records)
	save("", "report.txt", text)
	t.Log("\n" + text)
}

// TestReference plays every scenario's reference solution through the
// real harness, with no model, and checks that it passes, and that a
// wrong solution fails. A check that fails a right answer is caught here
// rather than in a paid run.
func TestReference(t *testing.T) {
	t.Parallel()
	if *models != "" || *against != "" {
		t.Skip("runs without -models")
	}
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap is not installed")
	}
	seen := map[string]bool{}
	for _, sc := range allScenarios() {
		if seen[sc.name] {
			t.Errorf("two scenarios named %s", sc.name)
		}
		seen[sc.name] = true
		t.Run(sc.name, func(t *testing.T) {
			t.Parallel()
			if sc.tier != tierRegression && sc.tier != tierCapability {
				t.Fatalf("tier %q", sc.tier)
			}
			if sc.solve == nil {
				if sc.ablation {
					t.Skip("an ablation arm without a reference")
				}
				t.Fatal("no reference solution")
			}
			if reason, transcript, _ := runOnce(&script{steps: sc.solve}, sc); reason != "" {
				t.Errorf("the reference fails: %s\n%s", reason, transcript)
			}
			if sc.wrong != nil {
				if reason, transcript, _ := runOnce(&script{steps: sc.wrong}, sc); reason == "" {
					t.Errorf("a wrong solution passes\n%s", transcript)
				}
			}
		})
	}
}

// compareRuns compares two runs, each given as its output directory
// (out/E0009-r3) or its records (../docs/experiments/.../E0009-r3.jsonl).
func compareRuns(t *testing.T) {
	t.Helper()
	a, b, ok := strings.Cut(*against, ",")
	if !ok {
		t.Fatal("-compare takes two runs: out/A,out/B")
	}
	load := func(run string) ([]record, string) {
		file, name := filepath.Join(run, "results.jsonl"), filepath.Base(run)
		if base, ok := strings.CutSuffix(filepath.Base(run), ".jsonl"); ok {
			file, name = run, base
		}
		records, err := readRecords(file)
		if err != nil {
			t.Fatal(err)
		}
		return records, name
	}
	ra, na := load(a)
	rb, nb := load(b)
	t.Log("\n" + compare(ra, rb, na, nb))
}

// isInfra says whether a reason is a failure outside the model: the API or
// the harness did not finish the run, so it says nothing about the model.
func isInfra(reason string) bool {
	return strings.HasPrefix(reason, "run failed: ") || strings.HasPrefix(reason, "config: ")
}

// measure takes a trial's costs from its outcome.
func measure(o *outcome) record {
	var r record
	if o == nil {
		return r
	}
	r.Calls = len(o.calls)
	r.Failed = o.failedCalls()
	r.Input = o.usage.InputTokens
	r.Uncached = o.usage.InputTokens - o.usage.CachedTokens
	r.Output = o.usage.OutputTokens
	for _, c := range o.calls {
		if c.name != "edit" {
			continue
		}
		if strings.Contains(c.output, "matched only once") {
			r.Loose++
		}
		if strings.Contains(c.output, "lines most like") || strings.Contains(c.output, "already in the file") {
			r.Hinted++
		}
	}
	return r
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

// runOnce runs one trial of a scenario.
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
		a, err = agent.New(agent.Config{Model: rec, Instructions: sc.turnInstructions(), Tools: sc.tools})
		if err != nil {
			return "config: " + err.Error(), "", nil
		}
		res, err = a.Run(ctx, agent.Turn{History: history}, func(e agent.Event) { events = append(events, e) })
	}

	o = &outcome{stop: res.Stop, usage: res.Usage, files: files, start: sc.files}
	for i := range events {
		e := &events[i]
		switch e.Type {
		case agent.EventToolCall:
			var in map[string]any
			json.Unmarshal([]byte(e.Input), &in)
			o.calls = append(o.calls, call{name: e.Tool, input: in})
		case agent.EventToolResult:
			c := &o.calls[len(o.calls)-1]
			c.output, c.isError = e.Output, e.IsError
		default:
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
		if err = os.WriteFile(p, []byte(content), 0o755); err != nil {
			return agent.Result{}, nil, nil, err
		}
	}
	cfg := server.Config{Model: model, Store: localStore(root), Sources: sc.sources, Tools: sc.sandboxTools}
	if len(sc.sources) > 0 {
		cmd, terr := agentTool()
		if terr != nil {
			return agent.Result{}, nil, nil, terr
		}
		cfg.ToolCommand = cmd
		cfg.Sandbox.ReadOnly = []string{filepath.Dir(cmd)}
	}
	var refs []skills.Ref
	if len(sc.skills) > 0 {
		bundles := filepath.Join(root, "bundles")
		os.MkdirAll(bundles, 0o755)
		bucket := httptest.NewServer(http.FileServer(http.Dir(bundles)))
		defer bucket.Close()
		order := sc.skillOrder
		if order == nil {
			order = slices.Sorted(maps.Keys(sc.skills))
		}
		for _, name := range order {
			ref, serr := makeSkill(filepath.Join(root, "skill-"+name), bundles, name, sc.skills[name])
			if serr != nil {
				return agent.Result{}, nil, nil, serr
			}
			ref.URL = bucket.URL + "/" + strings.TrimPrefix(ref.Digest, "sha256:") + ".tar.zst"
			refs = append(refs, ref)
		}
		cfg.Skills = &skills.Store{Origins: []string{bucket.URL}, Cache: filepath.Join(root, "skills")}
		cfg.MaxCatalogBytes = sc.maxCatalog
	}
	srv, err := server.New(cfg)
	if err != nil {
		return agent.Result{}, nil, nil, err
	}
	body, _ := json.Marshal(server.TurnRequest{ConversationID: "conv", Instructions: sc.turnInstructions(), History: history, Skills: refs})
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/turns", bytes.NewReader(body))
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		return agent.Result{}, nil, nil, fmt.Errorf("status %d: %s", w.Code, w.Body)
	}
	var result server.TurnResult
	for block := range strings.SplitSeq(w.Body.String(), "\n\n") {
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
			return nil //nolint:nilerr // what can't be read is left out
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
		return "", fmt.Errorf("build agent-tool: %w: %s", err, out)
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
