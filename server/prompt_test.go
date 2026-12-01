package server

import (
	"encoding/json"
	"flag"
	"os"
	"testing"

	"github.com/den-agent/harness/skills"
	"github.com/den-agent/harness/source"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden")

// The whole system prompt, byte for byte, for configurations that cover
// every branch of the harness, tools and skills sections. A change here is
// a change to what the model reads: see CONTRIBUTING.md.
func TestSystemPromptGolden(t *testing.T) {
	mk := func(name, summary, input string, approval bool) source.Tool {
		return source.Tool{
			Name: name, Summary: summary, InputSchema: json.RawMessage(input), Approval: approval,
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
	list := shop(mk("listOrders", "List orders.", `{"type":"object","properties":{"status":{"type":"string","enum":["open","paid"]},"limit":{"type":"integer","minimum":1,"maximum":50}}}`, false))
	full := shop(
		mk("listOrders", "List orders.", `{"type":"object","properties":{"status":{"type":"string","enum":["open","paid"]},"limit":{"type":"integer","minimum":1,"maximum":50}}}`, false),
		mk("cancelOrder", "Cancel a pending order.", `{"type":"object","properties":{"id":{"type":"string"},"reason":{"type":"string"}},"required":["id"]}`, true),
	)
	down := &opened{name: "crm", down: "list the tools: 503 Service Unavailable: crm is restarting", tools: map[string]tool{}}
	skillList := []skills.Skill{
		{Name: "refunds", Description: "How to refund an order:\n  check, then ask."},
		{Name: "reports", Description: "Build the weekly sales report.", Metadata: map[string]string{"when": "Use when asked for the weekly sales report."}},
		{Name: "returns", Description: "Handle a return."},
	}
	for _, c := range []struct {
		name    string
		cfg     Config
		sources []*opened
		skills  []skills.Skill
	}{
		{"prompt-bare", Config{}, nil, nil},
		{"prompt-bash-only", Config{Tools: []string{"bash"}}, []*opened{list}, nil},
		{"prompt-full", Config{PackageProxy: "http://proxy:4873"}, []*opened{full, down}, skillList},
		{"prompt-all-down", Config{}, []*opened{down, {name: "docs", down: "Get \"http://docs/catalog\": dial tcp: connection refused\nmore", tools: map[string]tool{}}}, nil},
	} {
		c.cfg.Model, c.cfg.Store = &script{}, &dirs{}
		s, err := New(c.cfg)
		if err != nil {
			t.Fatal(err)
		}
		golden(t, c.name, s.systemPrompt("You are the shop's assistant.", c.sources, c.skills))
	}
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
