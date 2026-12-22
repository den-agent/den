package server

import (
	"encoding/json"
	"flag"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/den-agent/den/api"
	"github.com/den-agent/den/sandbox"
	"github.com/den-agent/den/source"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden")

// The whole system prompt, byte for byte, for configurations that cover
// every branch of the harness, tools and skills sections. A change here is
// a change to what the model reads: see CONTRIBUTING.md.
// F-CTX-01 1, 2, 3, 4, A1, A2, A3, A4; F-MEM-02 1, 2.
func TestSystemPromptGolden(t *testing.T) {
	mk := func(name, summary, input string) source.Tool {
		return source.Tool{
			Name: name, Summary: summary, InputSchema: json.RawMessage(input),
			OutputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
		}
	}
	shop := func(tools ...source.Tool) *opened {
		o := &opened{name: "shop", list: tools, tools: map[string]tool{}}
		for _, t := range tools {
			o.tools[t.Name] = tool{Tool: t}
		}
		return o
	}
	list := shop(mk("listOrders", "List orders.", `{"type":"object","properties":{"status":{"type":"string","enum":["open","paid"]},"limit":{"type":"integer","minimum":1,"maximum":50}}}`))
	full := shop(
		mk("listOrders", "List orders.", `{"type":"object","properties":{"status":{"type":"string","enum":["open","paid"]},"limit":{"type":"integer","minimum":1,"maximum":50}}}`),
		mk("cancelOrder", "Cancel a pending order.", `{"type":"object","properties":{"id":{"type":"string"},"reason":{"type":"string"}},"required":["id"]}`),
	)
	skillList := []api.Skill{
		{Name: "refunds", When: "How to refund an order:\n  check, then ask."},
		{Name: "reports", When: "Use when asked for the weekly sales report."},
		{Name: "returns", When: "Handle a return."},
	}
	withMem, _ := withMemoryTool(nil, true)
	mem, problem := openSources(withMem)
	if problem != "" {
		t.Fatal(problem)
	}
	for _, c := range []struct {
		name    string
		cfg     Config
		sources []*opened
		skills  []api.Skill
		plugins []api.Plugin
		vision  bool
		egress  *api.Egress
	}{
		{"prompt-bare", Config{}, nil, nil, nil, false, nil},
		{"prompt-bash-only", Config{Tools: []string{"bash"}}, []*opened{list}, nil, nil, false, nil},
		{"prompt-full", Config{PackageProxy: "http://proxy:4873"}, []*opened{full}, skillList, nil, false, nil},
		{"prompt-memory", Config{}, append([]*opened{list}, mem...), nil, nil, false, nil},
		{"prompt-vision", Config{}, nil, nil, nil, true, nil},
		{"prompt-plugin", Config{}, nil, append(slices.Clip(skillList), api.Skill{Name: "shop:pricing", When: "Use when asked what an item costs."}), []api.Plugin{{Name: "shop"}}, false, nil},
		{"prompt-plugin-context", Config{}, []*opened{list, mem[0]}, skillList, []api.Plugin{
			{Name: "explain", Context: []api.PluginContext{{Name: "Explanatory", Text: "Explain your choices.\n\nKeep it short.\n"}}},
			{Name: "tone", Context: []api.PluginContext{{Name: "formal", Text: "Write formally."}}},
		}, false, nil},
		{"prompt-egress", Config{Egress: true}, nil, nil, nil, false, &api.Egress{Hosts: []string{"api.example.com"}}},
		{"prompt-egress-fetch", Config{Egress: true, Fetch: true}, nil, nil, nil, false, &api.Egress{Hosts: []string{"api.example.com"}}},
		{"prompt-egress-ask", Config{Egress: true, PackageProxy: "http://proxy:4873"}, nil, nil, nil, false, &api.Egress{Ask: true}},
		{"prompt-unsaved", Config{}, nil, nil, nil, false, nil},
		{"prompt-subagent-task", Config{Subagent: SubagentTask}, []*opened{list}, nil, nil, false, nil},
		{"prompt-subagent-request", Config{Subagent: SubagentRequest}, nil, nil, nil, false, nil},
		{"prompt-subagent-fork", Config{Subagent: SubagentTask, SubagentFork: SubagentForkAlways}, nil, nil, nil, false, nil},
		{"prompt-subagent-choose", Config{Subagent: SubagentTask, SubagentFork: SubagentForkChoose}, nil, nil, nil, false, nil},
	} {
		c.cfg.Model, c.cfg.Store = &script{}, &dirs{}
		c.cfg.Sandbox.MaxInline = testInline
		s, err := New(c.cfg)
		if err != nil {
			t.Fatal(err)
		}
		saved := c.name != "prompt-unsaved"                       // a turn with no workspace.to
		subagents := strings.HasPrefix(c.name, "prompt-subagent") // a turn with subagents
		golden(t, c.name, s.systemPrompt("You are the shop's assistant.", c.sources, c.skills, c.plugins, c.vision, saved, c.egress, subagents))
	}
	// A runtime with subagents, on a turn that does not ask for them, reads
	// as one without.
	if s, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: &script{}, Store: &dirs{}, Subagent: SubagentTask}); err != nil {
		t.Fatal(err)
	} else if got := s.systemPrompt("x", nil, nil, nil, false, true, nil, false); strings.Contains(got, "agent-run") {
		t.Fatalf("a turn without subagents is offered agent-run:\n%s", got)
	}
	// What a subagent reads: its own harness section, and only the tools
	// that change nothing.
	s, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: &script{}, Store: &dirs{}, Subagent: SubagentTask})
	if err != nil {
		t.Fatal(err)
	}
	read := mk("listOrders", "List orders.", `{"type":"object","properties":{"status":{"type":"string","enum":["open","paid"]}}}`)
	read.ReadOnly = true
	mixed := shop(read, mk("cancelOrder", "Cancel a pending order.", `{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`))
	golden(t, "prompt-subagent", "You are the shop's assistant.\n\n"+s.subagentSystem+section(toolsSection(readOnlySources([]*opened{mixed}))))
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := "testdata/" + name + ".golden"
	if *update {
		os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update)", err)
	}
	if got != string(want) {
		t.Errorf("%s changed; run go test -update and review the diff\n%s", path, got)
	}
}
