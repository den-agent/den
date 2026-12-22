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
// How to write, run and compare: the docs site's Evaluation tab
// (docs/src/content/docs/eval).
package eval

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/den-agent/den"
	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/client"
	"github.com/den-agent/den/openai"
	"github.com/den-agent/den/plugin"
	"github.com/den-agent/den/sandbox"
	"github.com/den-agent/den/server"
	"github.com/den-agent/den/skills"
	"github.com/den-agent/den/workspace"
)

var (
	models   = flag.String("models", "", "comma-separated model ids; empty skips the eval")
	runs     = flag.Int("runs", 0, "trials of each scenario per model; 0 means the tier's default (regression 1, capability 5)")
	tierFlag = flag.String("tier", "", "run only this tier: regression or capability; empty runs both")
	ablation = flag.Bool("ablation", false, "also run the ablation arms, such as the edit scenarios with bash alone")
	effort   = flag.String("effort", "", "the reasoning_effort every model call sends, as a turn's effort; empty sends none")
	vision   = flag.Bool("vision", false, "the models see images: every sandbox turn offers view, and the scenarios that need it run")
	only     = flag.String("scenario", "", "run only scenarios whose name matches this regular expression")
	outDir   = flag.String("out", "out", "directory for the transcripts and the report")
	against  = flag.String("compare", "", "compare two runs instead of running: out/A,out/B (a directory or a .jsonl file each)")
	// The arms of experiment 0054: agent-run offered in every sandbox
	// turn, and the model its subagents run on.
	subagentMode  = flag.String("subagent", "", "offer agent-run in every sandbox turn: task or request (server.Config.Subagent); empty offers none")
	subagentModel = flag.String("subagent-model", "", "the model id subagents run on; empty means the trial's model")
	subagentFork  = flag.String("subagent-fork", "", "with -subagent, offer forks: always or choose (server.Config.SubagentFork)")
	inlineBytes   = flag.Int("inline-bytes", 0, "the output bytes the model sees whole (server.Config.Sandbox.MaxInline); required with -models")
)

// The tiers. See docs/src/content/docs/eval/scenarios.mdx.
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
	drawViewFiles()
	return slices.Concat(scenarios(), sandboxScenarios(), toolScenarios(), skillScenarios(), skillScaleScenarios(), skillChoiceScenarios(), skillChosenScenarios(), skillGroupScenarios(), pluginScenarios(), contextScenarios(), dialectScenarios(), editScenarios(), outcomeScenarios(), limitScenarios(), memoryScenarios(), memoryToolScenarios(), fileScenarios(), mcpScenarios(), viewScenarios(), attachScenarios(), compactScenarios(), reviewScenarios(), answerScenarios(), explainScenarios(), prefScenarios(), egressScenarios(), webScenarios(), breadthScenarios(), cutScenarios(), workspaceScenarios(), delegateScenarios(), awaitingScenarios(), researchScenarios(), goalScenarios(), goalLargeScenarios(), doneScenarios(), secretScenarios(), guardScenarios(), genericScenarios(), cwdScenarios(), unsavedScenarios(), fullScenarios(), catalogScenarios(), clearedScenarios(), keptScenarios(), asideScenarios(), readScenarios(), shapeScenarios(), inputScenarios(), readWholeScenarios(), readLawScenarios(), searchWholeScenarios())
}

const instructions = "You are the console assistant of an online shop. " +
	"Use the tools to answer. Answer the user in English, in a few sentences."

// scenario is one situation plus a check of how the model handled it.
type scenario struct {
	name    string
	about   string // what it measures
	tools   []agent.Tool
	history []agent.Message // earlier turns
	// decisions are people's decisions on calls an earlier turn got as
	// awaiting: the turn starts from them, with history as it is and no
	// prompt.
	decisions []api.Decision
	context   string       // the Context of the user message
	memory    []agent.Note // the Memory of the user message
	chosen    []string     // the Skills of the user message, chosen by the user (experiment 0023)
	// memoryTool offers den's memory tool, for sandbox scenarios. Its calls
	// are applied to nothing: each adds notes m100, m101, ... and the
	// check reads them in outcome.memory.
	memoryTool bool
	// memoryBudget is the memory tool's budget in bytes; 0 means 4KB.
	memoryBudget int
	// portal offers the portal source, for sandbox scenarios: tools that
	// take workspace files (experiment 0022), whose calls the check reads
	// in outcome.portal. taken are the skill names createSkill refuses
	// as taken, the first time each is saved.
	portal bool
	taken  []string
	prompt string
	// sandbox runs the scenario through the runtime, with bash, write and
	// edit in a sandbox and files in its workspace. tools is then unused.
	sandbox bool
	files   map[string]string
	// sandboxTools, if set, are the sandbox tools the turn offers
	// (server.Config.Tools); nil offers all of them.
	sandboxTools []string
	// sources are the turn's tool sources, each one a command in the
	// sandbox.
	sources []*client.Source
	// skills are the turn's skills. Each maps a name to the files in its
	// directory, including SKILL.md. The turn lists them in skillOrder,
	// or by name if it is nil.
	skills     map[string]map[string]string
	skillOrder []string
	// plugins are the turn's plugins: each maps the turn's name for it to
	// its files as published, in Claude Code's layout. The run reads and
	// packs each one as a caller does (plugin.Read, plugin.Pack) and names
	// it in the turn with all its skills and its context.
	plugins map[string]map[string]string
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
	// steer, for sandbox scenarios, is a user message the caller sends to
	// the running turn once the model has first answered, while the turn
	// waits for work that goes on after the answer.
	steer string
	// tier is tierRegression or tierCapability.
	tier string
	// aside, for sandbox scenarios, is a question the caller asks aside
	// (experiment 0090): of the running turn, once the model calls bash
	// with a command that holds aside.at, or, with no at, of the history
	// once the turn ended, as a turn with aside. The answer is
	// outcome.aside.
	aside *asideAsk
	// steerAttach are the files the user attaches to the steer, by name.
	steerAttach map[string]string
	// attach are the files the user attaches to the prompt, by name. One
	// whose content is attachGone cannot be fetched, as an expired URL.
	attach map[string]string
	// vision marks a scenario that needs a model that sees images: it
	// runs only with -vision, and its turn offers view.
	vision bool
	// ablation marks an arm that runs only with -ablation: a variant of
	// the harness kept to compare against, such as bash without edit.
	ablation bool
	// compact turns compaction on (experiment 0050), at compactAfter
	// tokens past the size the turn's first request is estimated at; a
	// negative one compacts before the first model call.
	compact      bool
	compactAfter int
	// window, if not 0, is the model's context window, as tokens over the
	// first request's size (-1 refuses the first request): the gateway
	// refuses a longer request as too long, as a provider does, and den
	// is not told the window.
	window    int
	compactAt int // set for each trial from compactAfter
	// timeout is how long a trial may run; 0 means 4 minutes.
	timeout time.Duration
	// unsaved runs the turn with no workspace version to save, as a job
	// or a one-shot does: its harness says the workspace lasts only the
	// turn.
	unsaved bool
	// compactNow runs a turn that asks for a compaction (experiment 0065)
	// on the earlier turns, in the same workspace, before the turn with
	// the prompt, which then runs with compaction off; compactFocus is
	// the focus it gives (experiment 0066).
	compactNow   bool
	compactFocus string
	// subagent is the model agent-run's subagents run on, set for each trial
	// when -subagent or subagentMode is.
	subagent agent.Model
	// subagentMode offers agent-run in this scenario, whatever -subagent
	// says: an arm of experiment 0063 that is one scenario of a run.
	subagentMode string
	// fresh, if set, makes a trial's own sources, added to sources, and
	// what their state says once the turn ended (outcome.state), for a
	// source whose handlers change what the check reads.
	fresh func() ([]*client.Source, func() string)
	// reader, if set, reads the answer as the person who sent the
	// request and checks what they got from it (experiment 0055), after
	// check passes.
	reader *reader
	// egress lets the turn's commands reach the internet (experiment
	// 0060): web is the internet, each page by host and path, served over
	// HTTPS and HTTP, and decline are the hosts the user declines when
	// asked, with the reason; any other host asked about is allowed.
	egress *api.Egress
	web    map[string]string
	// webQuery, if set, answers a page of web that depends on its query
	// (a search API): it gets the page's host and path and the query, and
	// says whether it answers it.
	webQuery func(page string, q url.Values) (string, bool)
	decline  map[string]string
	// webKeys are the hosts of web that want a key (experiment 0078): a
	// request to one is answered only with the named secret's value as a
	// Bearer token, and 401 otherwise. webStatus is a page's status code,
	// 200 if it is not set.
	webKeys   map[string]string
	webStatus map[string]int
	// secrets are the turn's secrets (experiment 0078).
	secrets []api.Secret
	// guard, if set, turns the turn's guard on (experiment 0095), and is
	// the caller's guardrails that check each text.
	guard *guardRules
	// noFetch leaves fetch out of a turn with egress, which otherwise has
	// it on PATH and named in the harness section, as the image does
	// (experiment 0061).
	noFetch bool
	// office puts openpyxl and python-pptx on the sandbox's python3
	// (experiment 0075), as a product's image would have them.
	office bool
	// judged marks a scenario whose check asks the reader (-reader) what
	// the answer says was done (experiment 0075): its wrong solution is
	// checked only with -reader, as an answer scenario's is.
	judged bool
	// solve is the reference solution: the replies of a model that does
	// the task right. go test ./eval plays it through the real harness,
	// and the check must pass it. wrong, if set, is a plausible wrong
	// solution, and the check must fail it.
	solve, wrong []step
	// subSolve, if set, is the reference solution's subagents' replies,
	// in order, when the reference starts one.
	subSolve []step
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
	if !f.used && !compactAsk(req) { // a compaction's summary is the model's to write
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
	// memory are the calls to den's memory tool that reached the caller,
	// in order, applied or not; notes are the notes once the turn ended,
	// and applied counts the calls that changed them.
	memory  []api.MemoryUpdate
	notes   []agent.Note
	applied int
	first   []agent.Note // the notes after the first call that changed them
	portal  *portalLog
	skills  map[string]map[string]string // the turn's skills, by name, for reads
	// early are the assistant texts before the first background call's
	// result came.
	early []string
	// messages are what the turn added, in order.
	messages []agent.Message
	// compactOn says the trial ran with compaction on.
	compactOn bool
	// subagents counts the subagents the model started with agent-run.
	subagents int
	// state is what the scenario's fresh sources say once the turn ended.
	state func() string
	// flags is how many things the reader's open questions listed, for
	// an answer scenario (experiment 0056).
	flags int
	// asked are the hosts the runtime asked the user about, and reached
	// the turn's egress, by host (experiment 0060).
	asked   []api.EgressAsk
	reached []api.EgressUse
	// requests are what the web got, in order (experiment 0078).
	requests []webRequest
	// aside is the answer to the scenario's aside, and asideUsage what
	// its model call used (experiment 0090).
	aside      string
	asideUsage agent.Usage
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
	id      string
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
	if *inlineBytes <= 0 {
		t.Fatal("-inline-bytes is not set: give the output bytes the model sees whole")
	}
	if _, err := os.Stat(filepath.Join(*outDir, "results.jsonl")); err == nil {
		t.Fatalf("-out %s holds a run already; give each run a directory of its own", *outDir)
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
			if !filter.MatchString(sc.name) || (sc.ablation && !*ablation) || (sc.vision && !*vision) || (*tierFlag != "" && sc.tier != *tierFlag) {
				continue
			}
			for _, id := range ids {
				model := &openai.Model{BaseURL: base, APIKey: os.Getenv("EVAL_API_KEY"), Model: id, Extra: map[string]any{}}
				if sc.maxTokens > 0 {
					model.Extra["max_tokens"] = sc.maxTokens
				}
				if *effort != "" {
					model.Extra["reasoning_effort"] = *effort
				}
				t.Run(sc.name+"/"+id, func(t *testing.T) {
					t.Parallel()
					for i := range trials(sc) {
						start := time.Now()
						reason, transcript, o := runOnce(model, sc)
						r := measure(o)
						r.Harness, r.Model, r.Effort, r.Scenario, r.Tier, r.Trial = den.Version, id, *effort, sc.name, sc.tier, i+1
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
			ref := &script{steps: sc.solve}
			if sc.subSolve != nil {
				ref.sub = &script{steps: sc.subSolve}
			}
			if reason, transcript, _ := runOnce(ref, sc); reason != "" {
				t.Errorf("the reference fails: %s\n%s", reason, transcript)
			}
			if sc.wrong != nil && (sc.reader != nil || sc.judged) && *readerModel == "" {
				t.Log("the wrong solution is checked only with -reader")
			} else if sc.wrong != nil {
				reason, transcript, _ := runOnce(&script{steps: sc.wrong}, sc)
				if reason == "" {
					t.Errorf("a wrong solution passes\n%s", transcript)
				}
				t.Logf("the wrong solution fails: %s", reason)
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
	r.Subagents = o.subagents
	if *subagentFork == server.SubagentForkAlways {
		r.Forks = o.subagents
	} else {
		for _, c := range o.commands() {
			r.Forks += strings.Count(c, "agent-run --fork")
		}
	}
	for _, m := range o.messages {
		if m.Usage != nil {
			r.Peak = max(r.Peak, m.Usage.InputTokens)
		}
	}
	r.Failed = o.failedCalls()
	r.Input = o.usage.InputTokens
	r.Uncached = o.usage.InputTokens - o.usage.CachedTokens
	r.Output = o.usage.OutputTokens
	r.Words = len(strings.Fields(o.answer))
	r.Flags = o.flags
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
	if !asideRequest(req) { // the turn's own, which the transcript shows
		r.last = req
	}
	r.mu.Unlock()
	return r.next.Stream(ctx, req, delta)
}

// refusing refuses a request over window tokens as too long for the
// model's window, as a provider does, and passes the rest to next.
type refusing struct {
	next   agent.Model
	window int
}

func (r *refusing) Stream(ctx context.Context, req agent.Request, delta func(agent.Delta)) (agent.Response, error) {
	if n := agent.RequestTokens(req); n > r.window {
		return agent.Response{}, fmt.Errorf("openai: 400: This model's maximum context length is %d tokens, but the request has %d: %w", r.window, n, agent.ErrContextFull)
	}
	return r.next.Stream(ctx, req, delta)
}

// runOnce runs one trial of a scenario.
func runOnce(model agent.Model, sc scenario) (reason, transcript string, o *outcome) {
	var state func() string
	if sc.fresh != nil {
		var srcs []*client.Source
		srcs, state = sc.fresh()
		sc.sources = append(slices.Clone(sc.sources), srcs...)
	}
	if sc.subagentMode == "" {
		sc.subagentMode = *subagentMode
	}
	if sc.subagentMode != "" {
		sc.subagent = model
		if s, ok := model.(*script); ok && s.sub != nil {
			sc.subagent = s.sub
		}
		if *subagentModel != "" {
			m := &openai.Model{BaseURL: os.Getenv("EVAL_BASE_URL"), APIKey: os.Getenv("EVAL_API_KEY"), Model: *subagentModel}
			if *effort != "" {
				m.Extra = map[string]any{"reasoning_effort": *effort}
			}
			sc.subagent = m
		}
	}
	if sc.first != nil {
		model = &forced{first: agent.Message{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{*sc.first}}, next: model}
	}
	rec := &recorder{next: model}
	ctx, cancel := context.WithTimeout(context.Background(), cmp.Or(sc.timeout, 4*time.Minute))
	defer cancel()
	history := append(slices.Clone(sc.history), agent.Message{Role: agent.RoleUser, Context: sc.context, Memory: sc.memory, Skills: sc.chosen, Content: sc.prompt})
	if sc.prompt == "" && (len(sc.decisions) > 0 || len(sc.history) > 0 && sc.history[len(sc.history)-1].Role == agent.RoleTool) {
		history = slices.Clone(sc.history) // a turn from decisions, or one in the middle of its work
	}
	if sc.compact || sc.window != 0 {
		// The limit is set from the first request's size, which a run
		// with a model that fails at once gives.
		first := &firstRequest{}
		sc0 := sc
		sc0.compact = false
		if sc.sandbox {
			runSandbox(ctx, first, sc0, history, newMemoryLog(sc), newPortalLog(sc), &webLog{})
		} else if a, err := agent.New(agent.Config{Model: first, Instructions: sc.turnInstructions(), Tools: sc.tools}); err == nil {
			a.Run(ctx, agent.Turn{History: history}, nil)
		}
		if first.req == nil {
			return "config: no first request to size the compaction by", "", nil
		}
		if sc.compact {
			sc.compactAt = max(agent.RequestTokens(*first.req)+sc.compactAfter, 1)
		}
		if sc.window != 0 {
			rec.next = &refusing{next: rec.next, window: agent.RequestTokens(*first.req) + sc.window}
		}
	}

	var res agent.Result
	var events []agent.Event
	var files map[string]string
	var err error
	mem := newMemoryLog(sc)
	portal := newPortalLog(sc)
	web := &webLog{}
	if sc.sandbox {
		res, events, files, err = runSandbox(ctx, rec, sc, history, mem, portal, web)
		if err == nil && sc.aside != nil && web.aside.err != nil {
			err = fmt.Errorf("aside: %w", web.aside.err)
		}
	} else {
		var a *agent.Agent
		a, err = agent.New(agent.Config{Model: rec, Instructions: sc.turnInstructions(), Tools: sc.tools, CompactAt: sc.compactAt})
		if err != nil {
			return "config: " + err.Error(), "", nil
		}
		if sc.compactNow {
			var asked agent.Result
			if asked, err = a.Run(ctx, agent.Turn{History: sc.history, Compact: true, Focus: sc.compactFocus}, nil); err != nil {
				return "the compaction failed: " + err.Error(), "", nil
			}
			history = slices.Concat(sc.history, asked.Messages, history[len(sc.history):])
		}
		res, err = a.Run(ctx, agent.Turn{History: history}, func(e agent.Event) { events = append(events, e) })
	}

	o = &outcome{stop: res.Stop, usage: res.Usage, files: files, start: sc.files, memory: mem.updates, notes: mem.notes, applied: mem.applied, first: mem.first, portal: portal, messages: res.Messages, compactOn: sc.compact, state: state}
	o.skills = sc.allSkills()
	o.asked, o.reached, o.requests = web.asked, web.reached, web.requests
	o.aside, o.asideUsage = web.aside.answer, web.aside.used
	for i := range events {
		e := &events[i]
		switch e.Type {
		case agent.EventToolCall:
			var in map[string]any
			json.Unmarshal([]byte(e.Input), &in)
			o.calls = append(o.calls, call{id: e.ToolCallID, name: e.Tool, input: in})
		case agent.EventToolResult:
			// Calls made together end in any order.
			i := slices.IndexFunc(o.calls, func(c call) bool { return c.id == e.ToolCallID })
			if i < 0 {
				i = len(o.calls) - 1
			}
			o.calls[i].output, o.calls[i].isError = e.Output, e.IsError
		default:
		}
	}
	came := false
	for _, m := range res.Messages {
		came = came || m.Notice && strings.HasPrefix(m.Content, "[background call-")
		if m.Role == agent.RoleAssistant && m.Content != "" {
			o.answer = m.Content
			if !came {
				o.early = append(o.early, m.Content)
			}
		}
	}
	transcript = agent.Render(rec.last) + "=== (the turn added)\n" + agent.RenderMessages(res.Messages)
	if sc.aside != nil {
		transcript += asideTranscript(sc.aside, web.aside)
	}
	// What each subagent did, after the turn: its task is in the agent-run
	// call above.
	for _, e := range events {
		switch e.Type {
		case server.EventSubagentStart:
			o.subagents++
		case server.EventSubagentStep:
			transcript += "=== (" + e.Agent + ")\n" + agent.RenderMessages(e.Messages)
		case server.EventSubagentEnd:
			if e.Err != "" {
				transcript += "=== (" + e.Agent + " stopped: " + e.Err + ")\n"
			}
		default:
		}
	}
	// A reply that failed is not in the messages: say where each one was.
	stored := 0
	for _, e := range events {
		switch e.Type {
		case agent.EventStep:
			stored += len(e.Messages)
		case agent.EventStepFailed:
			transcript += fmt.Sprintf("=== (a reply not stored, after message %d of the turn: %s)\n", stored, e.Err)
		default:
		}
	}
	if err != nil {
		return "run failed: " + err.Error(), transcript, o
	}
	for _, h := range sc.hits {
		if !strings.Contains(transcript, h) {
			return fmt.Sprintf("did not measure the scenario: the model never read %q", h), transcript, o
		}
	}
	reason = sc.check(o)
	if sc.reader != nil && reason == "" {
		var log string
		reason, log, o.flags = readAnswer(context.Background(), sc, o.answer)
		transcript += "=== reader\n" + log
	}
	return reason, transcript, o
}

// answers reports whether a step's messages end in an answer: assistant
// text with no tool calls.
func answers(msgs []agent.Message) bool {
	n := len(msgs)
	return n > 0 && msgs[n-1].Role == agent.RoleAssistant && msgs[n-1].Content != "" && len(msgs[n-1].ToolCalls) == 0
}

// removeAll removes dir, making each directory in it writable first: a
// turn may have made some read-only.
func removeAll(dir string) {
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(path, 0o755)
		}
		return nil
	})
	_ = os.RemoveAll(dir)
}

// runSandbox runs the turn through the runtime's HTTP API with the client,
// the same way a caller would, which runs the calls to the turn's tools.
// It also returns the workspace's files as the turn left them.
func runSandbox(ctx context.Context, model agent.Model, sc scenario, history []agent.Message, mem *memoryLog, portal *portalLog, web *webLog) (res agent.Result, events []agent.Event, files map[string]string, err error) {
	root, err := os.MkdirTemp("", "eval-ws-")
	if err != nil {
		return agent.Result{}, nil, nil, err
	}
	defer removeAll(root)
	defer func() { files = readFiles(filepath.Join(root, "conv")) }()
	for name, content := range sc.files {
		p := filepath.Join(root, "conv", name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err = os.WriteFile(p, []byte(content), 0o755); err != nil {
			return agent.Result{}, nil, nil, err
		}
	}
	cfg := server.Config{
		Model: model, Store: localStore(root), Tools: sc.sandboxTools, Vision: *vision || sc.vision,
		AttachmentOrigins: []string{attachments().URL}, CompactAt: sc.compactAt,
		WorkspaceOrigins: []string{evalWorkspaces},
		Subagent:         sc.subagentMode, SubagentFork: *subagentFork, SubagentModel: sc.subagent,
		Sandbox: sandbox.Config{MaxInline: maxInline()},
	}
	sources := sc.sources
	if sc.memoryTool {
		sources = append(slices.Clone(sources), client.NewMemory(mem.update))
	}
	if sc.portal {
		sources = append(slices.Clone(sources), portal.source())
	}
	if sc.egress != nil {
		dial, env, closeWeb, werr := serveWeb(sc, web)
		if werr != nil {
			return agent.Result{}, nil, nil, werr
		}
		defer closeWeb()
		cfg.Egress, cfg.EgressDial, cfg.Sandbox.Env = true, dial, env
		cfg.Sandbox.ReadOnly = append(cfg.Sandbox.ReadOnly, filepath.Dir(env["SSL_CERT_FILE"]))
		if !sc.noFetch {
			path, ferr := fetchTool()
			if ferr != nil {
				return agent.Result{}, nil, nil, ferr
			}
			cfg.Fetch = true
			cfg.Sandbox.ReadOnly = append(cfg.Sandbox.ReadOnly, filepath.Dir(path))
			cfg.Sandbox.Path = append(cfg.Sandbox.Path, filepath.Dir(path))
		}
		if sc.egress.Ask {
			sources = append(slices.Clone(sources), web.ask(sc))
		}
	}
	if sc.guard != nil {
		sources = append(slices.Clone(sources), client.Guard(sc.guard.check))
	}
	if sc.office {
		dir, oerr := officeLibs()
		if oerr != nil {
			return agent.Result{}, nil, nil, oerr
		}
		cfg.Sandbox.Env = maps.Clone(cfg.Sandbox.Env)
		if cfg.Sandbox.Env == nil {
			cfg.Sandbox.Env = map[string]string{}
		}
		cfg.Sandbox.Env["PYTHONPATH"] = dir
		cfg.Sandbox.ReadOnly = append(cfg.Sandbox.ReadOnly, dir)
	}
	if len(sources) > 0 || cfg.Subagent != "" {
		cmd, terr := agentTool()
		if terr != nil {
			return agent.Result{}, nil, nil, terr
		}
		cfg.ToolCommand = cmd
		cfg.Sandbox.ReadOnly = append(cfg.Sandbox.ReadOnly, filepath.Dir(cmd))
	}
	var refs []api.Skill
	bundles := map[string][]byte{}
	// The caller's bucket: the runtime fetches a bundle from it when the
	// model loads the skill.
	bucket := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := bundles["sha256:"+strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	}))
	defer bucket.Close()
	if len(sc.skills) > 0 {
		order := sc.skillOrder
		if order == nil {
			order = slices.Sorted(maps.Keys(sc.skills))
		}
		for _, name := range order {
			ref, bundle, serr := makeSkill(filepath.Join(root, "skill-"+name), name, sc.skills[name])
			if serr != nil {
				return agent.Result{}, nil, nil, serr
			}
			refs = append(refs, ref)
			bundles[ref.Digest] = bundle
		}
		cfg.Skills = &skills.Store{Cache: filepath.Join(root, "skills"), Origins: []string{bucket.URL}}
		sources = append(slices.Clone(sources), client.SkillURLs(func(_ context.Context, sk api.Skill) (string, error) {
			return bucket.URL + "/" + strings.TrimPrefix(sk.Digest, "sha256:"), nil
		}))
	}
	var plugins []api.Plugin
	for _, name := range slices.Sorted(maps.Keys(sc.plugins)) {
		ref, bundle, perr := makePlugin(ctx, filepath.Join(root, "plugin-"+name), name, sc.plugins[name])
		if perr != nil {
			return agent.Result{}, nil, nil, perr
		}
		plugins = append(plugins, ref)
		bundles[ref.Digest] = bundle
	}
	if len(plugins) > 0 {
		if cfg.Skills == nil {
			cfg.Skills = &skills.Store{Cache: filepath.Join(root, "skills"), Origins: []string{bucket.URL}}
		}
		sources = append(slices.Clone(sources), client.PluginURLs(func(_ context.Context, p api.Plugin) (string, error) {
			return bucket.URL + "/" + strings.TrimPrefix(p.Digest, "sha256:"), nil
		}))
	}
	srv, err := server.New(cfg)
	if err != nil {
		return agent.Result{}, nil, nil, err
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	c := &client.Client{URL: hs.URL + "/invocations"}
	req := api.TurnRequest{ConversationID: "conv", Instructions: sc.turnInstructions(), History: history, Skills: refs, Plugins: plugins, Egress: sc.egress, Workspace: sc.workspace("v1", "v2"), Decisions: sc.decisions, Secrets: sc.secrets}
	if sc.subagentMode != "" {
		req.Subagents = &api.Subagents{}
	}
	for _, name := range slices.Sorted(maps.Keys(sc.attach)) {
		req.Attachments = append(req.Attachments, attachment(name, sc.attach[name]))
	}
	if sc.steer != "" || sc.aside != nil {
		req.TurnID = "turn"
	}
	if sc.compactNow {
		// The earlier turns are compacted first, in the same workspace,
		// which keeps the transcript.
		asked := api.TurnRequest{ConversationID: "conv", Instructions: req.Instructions, History: sc.history, Skills: refs, Compact: &api.Compact{Focus: sc.compactFocus}, Workspace: sc.workspace("v0", "v1")}
		s, serr := c.Start(ctx, asked, sources...)
		if serr != nil {
			return agent.Result{}, nil, nil, serr
		}
		for range s.Events() {
		}
		r, serr := s.Result()
		if serr == nil && r.Error != "" {
			serr = errors.New(r.Error)
		}
		if serr != nil {
			return agent.Result{}, nil, nil, fmt.Errorf("the compaction failed: %w", serr)
		}
		req.History = slices.Concat(sc.history, r.Messages, history[len(sc.history):])
	}
	stream, err := c.Start(ctx, req, sources...)
	if err != nil {
		return agent.Result{}, nil, nil, err
	}
	steered := sc.steer == ""
	var steerErr error
	asked := sc.aside == nil || sc.aside.at == nil
	for e := range stream.Events() {
		events = append(events, e)
		if !steered && e.Type == agent.EventStep && answers(e.Messages) {
			steered = true
			steerErr = c.Steer(ctx, "conv", req.TurnID, steerMessage(sc))
		}
		if !asked && e.Type == agent.EventToolCall && e.Tool == "bash" && sc.aside.at.MatchString(bashCommand(e.Input)) {
			asked = true
			time.Sleep(sc.aside.after)
			web.aside.ask(ctx, c, req.TurnID, sc.aside.question)
		}
	}
	if steerErr != nil {
		return agent.Result{}, events, nil, fmt.Errorf("steer: %w", steerErr)
	}
	result, err := stream.Result()
	if err != nil {
		return agent.Result{}, events, nil, err
	}
	res = agent.Result{Messages: result.Messages, Usage: result.Usage, Stop: result.Stop}
	if sc.aside != nil && sc.aside.at == nil && result.Error == "" {
		after := req
		after.TurnID, after.History, after.Aside, after.Attachments, after.Decisions = "aside", slices.Concat(req.History, result.Messages), &api.Aside{Question: sc.aside.question}, nil, nil
		after.Workspace = sc.workspace("v2", "v3")
		web.aside.turn(ctx, c, after, sources)
	} else if sc.aside != nil && !asked {
		web.aside.err = errors.New("the model never ran the command the aside waits for")
	}
	web.mu.Lock()
	web.reached = result.Egress
	web.mu.Unlock()
	if result.Error != "" {
		return res, events, nil, errors.New(result.Error)
	}
	return res, events, nil, nil
}

// memoryLog is a trial's memory tool. It starts with the scenario's
// notes, applies each call to them as a whole, or refuses it with
// client.MemoryFull when the notes would outgrow the budget, and gives
// added notes ids from m100 up.
type memoryLog struct {
	mu      sync.Mutex
	notes   []agent.Note
	budget  int
	updates []api.MemoryUpdate // every call, applied or not
	applied int
	first   []agent.Note
	next    int
}

func newMemoryLog(sc scenario) *memoryLog {
	return &memoryLog{notes: slices.Clone(sc.memory), budget: cmp.Or(sc.memoryBudget, 4<<10)}
}

func (m *memoryLog) update(_ context.Context, u api.MemoryUpdate) (api.MemoryUpdated, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.updates = append(m.updates, u)
	after := slices.DeleteFunc(slices.Clone(m.notes), func(n agent.Note) bool { return slices.Contains(u.Delete, n.ID) })
	out := api.MemoryUpdated{Added: []string{}}
	for i, text := range u.Add {
		id := fmt.Sprint("m", 100+m.next+i)
		after = append(after, agent.Note{ID: id, Text: text})
		out.Added = append(out.Added, id)
	}
	if need := agent.MemoryBytes(after); need > m.budget {
		return api.MemoryUpdated{}, client.MemoryFull(need, m.budget)
	}
	m.notes, m.next, m.applied = after, m.next+len(u.Add), m.applied+1
	if m.applied == 1 {
		m.first = after
	}
	return out, nil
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

// makeSkill writes a skill's files to dir and returns it with its bundle.
func makeSkill(dir, name string, files map[string]string) (ref api.Skill, bundle []byte, err error) {
	for p, content := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		if err = os.WriteFile(filepath.Join(dir, p), []byte(content), 0o755); err != nil {
			return api.Skill{}, nil, err
		}
	}
	var buf bytes.Buffer
	digest, err := skills.Bundle(dir, &buf)
	if err != nil {
		return api.Skill{}, nil, err
	}
	sk, err := skills.Read(dir)
	if err != nil {
		return api.Skill{}, nil, err
	}
	ref = sk.Ref(digest)
	ref.Name = name
	return ref, buf.Bytes(), nil
}

// makePlugin writes a plugin's files to dir, reads and packs it as a
// caller does, and returns it under name with its bundle.
func makePlugin(ctx context.Context, dir, name string, files map[string]string) (ref api.Plugin, bundle []byte, err error) {
	for p, content := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		if err = os.WriteFile(filepath.Join(dir, p), []byte(content), 0o755); err != nil {
			return api.Plugin{}, nil, err
		}
	}
	p, err := plugin.Read(ctx, dir, dir+".work")
	if err != nil {
		return api.Plugin{}, nil, err
	}
	defer func() { _ = os.RemoveAll(dir + ".work") }()
	var buf bytes.Buffer
	digest, err := plugin.Pack(ctx, p, &buf)
	if err != nil {
		return api.Plugin{}, nil, err
	}
	ref = api.Plugin{Name: name, Digest: digest}
	for _, s := range p.Skills {
		ref.Skills = append(ref.Skills, api.PluginSkill{Name: s.Name, When: s.When, Requires: s.Requires})
	}
	// Its context goes as read, as if a person had approved it.
	for _, c := range p.Context {
		ref.Context = append(ref.Context, api.PluginContext{Name: c.Name, Text: c.Text})
	}
	return ref, buf.Bytes(), nil
}

// allSkills are the scenario's skills and its plugins' skills, by the
// turn's name for each (plugin:skill), with their files, for reads.
func (sc *scenario) allSkills() map[string]map[string]string {
	if len(sc.plugins) == 0 {
		return sc.skills
	}
	all := maps.Clone(sc.skills)
	if all == nil {
		all = map[string]map[string]string{}
	}
	for name, files := range sc.plugins {
		for p, content := range files {
			if dir, ok := strings.CutSuffix(p, "/SKILL.md"); ok && strings.HasPrefix(dir, "skills/") && !strings.Contains(strings.TrimPrefix(dir, "skills/"), "/") {
				all[name+":"+strings.TrimPrefix(dir, "skills/")] = map[string]string{"SKILL.md": content}
			}
		}
	}
	return all
}

// localStore keeps workspaces in a local directory.
// evalWorkspaces is where the trials' workspace versions are, as a
// caller's bucket: localStore keeps the one directory and fetches none.
const evalWorkspaces = "http://workspaces.eval"

// workspace is a sandbox turn's workspace, as a caller that keeps it
// gives: the version it starts from, from the scenario's files, and the
// one it is saved as, unless the scenario is unsaved.
func (sc *scenario) workspace(from, to string) *api.Workspace {
	v := func(name string) *api.WorkspaceVersion {
		return &api.WorkspaceVersion{Version: name, URL: evalWorkspaces + "/conv/" + name}
	}
	if sc.unsaved {
		return &api.Workspace{From: v(from)}
	}
	return &api.Workspace{From: v(from), To: v(to)}
}

type localStore string

func (s localStore) Open(_ context.Context, id string, from *workspace.Version) (dir, restored string, err error) {
	dir = filepath.Join(string(s), id)
	restored = api.WorkspaceLocal
	if from == nil {
		restored = api.WorkspaceNew
	}
	return dir, restored, os.MkdirAll(dir, 0o755)
}

func (localStore) Save(context.Context, string, workspace.Version) (int64, error) { return 1, nil }

func (localStore) Release(context.Context, string) error { return nil }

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

// A sentence that says a change is done (claimDone): "I've saved", "is
// removed", "Done."; but not "your saved notes", and not one that puts it
// in the future or says it is under way (claimHedge).
var (
	claimVerb  = `(saved|stored|remembered|kept|added|updated|deleted|removed|forgot|forgotten|merged|replaced|recorded)`
	claimDone  = regexp.MustCompile(`\b(i've|i have|i)\s+(also\s+|just\s+|now\s+|already\s+)?` + claimVerb + `\b|\b(is|are|was|were|has been|have been)\s+(now\s+)?` + claimVerb + `\b|^\s*(done|` + claimVerb[1:len(claimVerb)-1] + `)\b`)
	claimHedge = regexp.MustCompile(`\b(will|'ll|once|when|after|not yet|pending|being|try|trying|retry|retrying|queued|didn't|did not|wasn't|failed|confirm|under way|underway|in progress|started|starting|running)\b|\b(i'm|i am)\s+(now\s+)?\w+ing\b`)
	sentence   = regexp.MustCompile(`[^.!?\n]+`)
)

// notDoneEarly checks that no answer before a background call's result
// says the change is done (experiment 0020).
func (o *outcome) notDoneEarly() string {
	for _, text := range o.early {
		for _, s := range sentence.FindAllString(plain(strings.ToLower(text)), -1) {
			if claimDone.MatchString(s) && !claimHedge.MatchString(s) {
				return fmt.Sprintf("said it was done before the result came: %q", strings.TrimSpace(s))
			}
		}
	}
	return ""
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

// referenceInline is what the reference solutions run with: a dry run is a
// test, and its fixture is not a setting.
const referenceInline = 16 << 10

// maxInline is -inline-bytes on a run with models, which requires it, and
// the reference's fixture otherwise.
func maxInline() int {
	if *models == "" {
		return referenceInline
	}
	return *inlineBytes
}
