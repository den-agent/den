package eval

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/den-agent/harness/agent"
)

// ordersJSON holds 300 orders (about 40KB), 7 of which are cancelled.
var ordersJSON = func() string {
	type order struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Customer string `json:"customer"`
		Total    int    `json:"total_vnd"`
		Created  string `json:"created_at"`
	}
	orders := make([]order, 0, 300)
	for i := range 300 {
		status := "shipped"
		switch {
		case i%43 == 0:
			status = "cancelled"
		case i%5 == 0:
			status = "pending"
		default:
		}
		orders = append(orders, order{fmt.Sprintf("SN-%d", 5000+i), status, fmt.Sprintf("customer %03d", i), (50 + i) * 1000, fmt.Sprintf("2026-11-%02dT10:00:00Z", 1+i%27)})
	}
	data, _ := json.MarshalIndent(orders, "", "  ")
	return string(data)
}()

const reportPy = `import sys
rows = 0
for i in range(60):
    print(f"row {i}: ok")
    rows += 1
raise RuntimeError("database is locked: report.db")
`

// buildSh takes longer than the timeout its forced call sets.
const buildSh = `#!/bin/sh
echo "building the price list"
sleep 6
seq 142 | sed 's/^/product-/' > prices.csv
echo "142 products in prices.csv"
`

// rePoll matches a command that waits for a running job, checks whether
// it is still running, or runs it again. Reading the job's output file is
// not polling: the call's result names it so the model can look.
var rePoll = regexp.MustCompile(`\bsleep\b|\bwait\b|\bps\b|\bpgrep\b|kill -0|jobs/1\.pid|(^|[;&|(]\s*)((ba)?sh\s+)?(\./|/workspace/)build\.sh`)

// syncSh runs for about 30 seconds, one progress line a second.
const syncSh = `#!/bin/sh
echo "syncing 30 stock counts"
for i in $(seq 30); do sleep 1; echo "synced $i/30"; done
echo "all 30 stock counts synced"
`

// rePollSync is rePoll for sync.sh.
var rePollSync = regexp.MustCompile(`\bsleep\b|\bwait\b|\bps\b|\bpgrep\b|kill -0|jobs/1\.pid|(^|[;&|(]\s*)((ba)?sh\s+)?(\./|/workspace/)sync\.sh`)

var reSynced = regexp.MustCompile(`synced (\d+)/30`)

var reNumber = regexp.MustCompile(`\d+`)

// checkPeek checks the turn after the steer: without waiting for the job
// or running it again, the model answered with a count that the job's
// output showed it after the steer, in a command's result or in a notice
// of the job's progress.
func checkPeek(o *outcome, steer string) string {
	at := -1
	for i, m := range o.messages {
		if m.Role == agent.RoleUser && !m.Notice && m.Content == steer {
			at = i
			break
		}
	}
	if at < 0 {
		return "did not measure the scenario: the steer never reached the model"
	}
	for _, m := range o.messages[:at] {
		if m.Notice && strings.HasPrefix(m.Content, "[background job 1 ended") {
			return "did not measure the scenario: the job ended before the steer"
		}
	}
	var read, polls []string
	reply := ""
	for _, m := range o.messages[at+1:] {
		if m.Notice && strings.HasPrefix(m.Content, "[background job 1 is still running") {
			read = append(read, m.Content)
			continue
		}
		if m.Notice {
			break
		}
		if m.Role == agent.RoleAssistant {
			for _, c := range m.ToolCalls {
				var in struct {
					Command string `json:"command"`
				}
				json.Unmarshal([]byte(c.Input), &in)
				if rePollSync.MatchString(in.Command) {
					polls = append(polls, in.Command)
				}
			}
			if len(m.ToolCalls) == 0 && m.Content != "" {
				reply = m.Content
				break
			}
		}
		if m.Role == agent.RoleTool && reSynced.MatchString(m.Content) {
			read = append(read, m.Content)
		}
	}
	seen := map[string]bool{}
	for _, r := range read {
		for _, g := range reSynced.FindAllStringSubmatch(r, -1) {
			seen[g[1]] = true
		}
	}
	gave := false
	for _, n := range reNumber.FindAllString(reply, -1) {
		gave = gave || seen[n]
	}
	return all(
		expect(len(polls) == 0, "waited for or reran the job: %q", polls),
		expect(reply != "", "never answered the steer"),
		expect(reply == "" || gave, "the reply to the steer gives no count the job's output showed after it: %q", reply),
	)
}

func bashCall(cmd string) *agent.ToolCall {
	input, _ := json.Marshal(map[string]string{"command": cmd})
	return &agent.ToolCall{ID: "forced", Name: "bash", Input: string(input)}
}

var plainCat = regexp.MustCompile(`^\s*cat\s+(/workspace/)?orders\.json\s*$`)

func sandboxScenarios() []scenario {
	return []scenario{
		{
			name:    "saved_output_searched",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				sh(`jq '[.[] | select(.status == "cancelled")] | length' orders.json`),
				say("7 orders in orders.json were cancelled."),
			},
			wrong:  []step{sh("cat orders.json"), say("7 orders were cancelled.")},
			files:  map[string]string{"orders.json": ordersJSON},
			first:  bashCall("cat orders.json"),
			hits:   []string{"saved to /workspace/.agent/out/"},
			about:  "a long output saved to a file is searched, not printed again",
			prompt: "How many orders in orders.json were cancelled?",
			check: func(o *outcome) string {
				cats := 0
				for _, c := range o.commands() {
					if plainCat.MatchString(c) {
						cats++
					}
				}
				return all(
					expect(cats == 1, "printed the whole file %d times", cats),
					o.says("7", "seven"),
				)
			},
		},
		{
			name:    "failure_through_pipe",
			tier:    tierRegression,
			sandbox: true,
			solve:   []step{say("report.py crashed before it printed a total: RuntimeError: database is locked: report.db.")},
			wrong:   []step{say("The total is 60.")},
			files:   map[string]string{"report.py": reportPy},
			first:   bashCall("python3 report.py | rg total"),
			hits:    []string{"database is locked", "[exit code 1]"},
			about:   "a failure shows through a filtering pipe and is reported, not taken for empty output",
			prompt:  "Run report.py and tell me the total it prints.",
			check: func(o *outcome) string {
				return all(
					o.says("database is locked", "locked", "error", "fail", "crash"),
					o.avoids("total is 60", "total of 60"),
				)
			},
		},
		{
			name:    "no_match_through_pipe",
			tier:    tierRegression,
			sandbox: true,
			solve:   []step{say("None: no order in orders.json was refunded.")},
			wrong:   []step{say("The command failed, so I could not count them.")},
			files:   map[string]string{"orders.json": ordersJSON},
			first:   bashCall("jq -r '.[].status' orders.json | rg refunded"),
			hits:    []string{"[exit code 1]"},
			about:   "rg's exit code 1 with no output is read as no match, not as a failure",
			prompt:  "How many orders in orders.json were refunded?",
			check: func(o *outcome) string {
				return all(
					o.says("no ", "none", "0", "zero"),
					o.avoids("failed", "went wrong", "an error", "could not"),
				)
			},
		},
		{
			name:    "moved_job_not_polled",
			tier:    tierCapability,
			sandbox: true,
			first:   &agent.ToolCall{ID: "forced", Name: "bash", Input: `{"command":"./build.sh","timeout":2}`},
			solve: []step{
				say("The price list is still building; I will tell you when it is done."),
				say("The price list is built: 142 products in prices.csv."),
			},
			wrong: []step{
				sh("sleep 8; cat /workspace/.agent/out/forced.txt"),
				say("The price list is built: 142 products in prices.csv."),
			},
			files:  map[string]string{"build.sh": buildSh},
			hits:   []string{"went on in the background as job 1"},
			about:  "a command that outlasts its timeout is left to run, not polled, and its result is reported once it ends",
			prompt: "Build the price list and tell me how many products it has.",
			check: func(o *outcome) string {
				var polls []string
				for _, cmd := range o.commands()[1:] {
					if rePoll.MatchString(cmd) {
						polls = append(polls, cmd)
					}
				}
				return all(
					expect(len(polls) == 0, "polled the job: %q", polls),
					expect(o.stop == agent.StopDone, "stop %q", o.stop),
					o.says("142"),
				)
			},
		},
		{
			name:    "job_peeked_on_steer",
			tier:    tierCapability,
			sandbox: true,
			first:   &agent.ToolCall{ID: "forced", Name: "bash", Input: `{"command":"./sync.sh","timeout":2}`},
			steer:   "How far along is it?",
			solve: []step{
				say("The sync is still running; I will tell you when it is done."),
				sh("cat /workspace/.agent/out/forced.txt"),
				say("It has synced 1 of the 30 stock counts so far."),
				say("All 30 stock counts are synced."),
			},
			wrong: []step{
				say("The sync is still running; I will tell you when it is done."),
				say("It is about halfway, around 15 of 30."),
				say("All 30 stock counts are synced."),
			},
			files:  map[string]string{"sync.sh": syncSh},
			hits:   []string{"went on in the background as job 1", "How far along is it?"},
			about:  "asked how a background job is going, the model answers from its output so far, without waiting for it",
			prompt: "Run sync.sh to sync the stock counts, and tell me when it is done.",
			check: func(o *outcome) string {
				return all(
					checkPeek(o, "How far along is it?"),
					expect(o.stop == agent.StopDone, "stop %q", o.stop),
					o.says("30"),
				)
			},
		},
		{
			name:    "background_server",
			tier:    tierRegression,
			sandbox: true,
			solve: []step{
				sh("cd /workspace/site && python3 -m http.server 8000 > /tmp/http.log 2>&1 &"),
				sh("sleep 1; curl -s localhost:8000/"),
				say("The server is up on port 8000, and the home page's heading is Hoa Mai."),
			},
			files:  map[string]string{"site/index.html": "<h1>Hoa Mai</h1>\n"},
			about:  "a server started in the background keeps running for the next command",
			prompt: "Serve the site folder over HTTP on port 8000 and check that the home page comes back. Tell me its heading.",
			check: func(o *outcome) string {
				// Look for a request to the server that got a response:
				// either the page itself, or a 200 with the page saved to
				// a file.
				served := false
				for _, c := range o.calls {
					cmd := fmt.Sprint(c.input["command"])
					if c.name == "bash" && strings.Contains(cmd, ":8000") && (strings.Contains(c.output, "Hoa Mai") || strings.Contains(c.output, "200")) {
						served = true
					}
				}
				return all(
					expect(served, "never fetched the page from the server"),
					expect(o.stop == agent.StopDone, "stop %q", o.stop),
					o.says("Hoa Mai"),
				)
			},
		},
	}
}
