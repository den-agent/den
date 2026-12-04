package eval

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
)

// record is one trial of one scenario on one model, as results.jsonl keeps
// it. The report and -compare are made from records only.
type record struct {
	Harness   string  `json:"harness,omitempty"` // harness.Version of the build that ran the trial
	Model     string  `json:"model"`
	Effort    string  `json:"effort,omitempty"` // the -effort the trial's model calls sent
	Scenario  string  `json:"scenario"`
	Tier      string  `json:"tier"`
	Trial     int     `json:"trial"`
	Pass      bool    `json:"pass"`
	Infra     bool    `json:"infra,omitempty"` // the run failed for a reason outside the model; not counted
	Reason    string  `json:"reason,omitempty"`
	Calls     int     `json:"calls"`
	Subagents int     `json:"subagents,omitempty"`         // subagents the model started with agent-run (experiments 0054, 0062)
	Forks     int     `json:"forks,omitempty"`             // of them, those started with agent-run --fork (experiment 0062)
	Peak      int     `json:"peak_input_tokens,omitempty"` // the largest request of the turn's own model, in input tokens (experiment 0062)
	Failed    int     `json:"failed_calls"`
	Input     int     `json:"input_tokens"`
	Uncached  int     `json:"uncached_tokens"`
	Output    int     `json:"output_tokens"`
	Loose     int     `json:"loose_edits,omitempty"`
	Hinted    int     `json:"hinted_edits,omitempty"`
	Words     int     `json:"answer_words,omitempty"`
	Flags     int     `json:"reader_flags,omitempty"`
	Seconds   float64 `json:"seconds"`
}

func readRecords(path string) ([]record, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []record
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var r record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		out = append(out, r)
	}
	return out, sc.Err()
}

// cell is the trials of one scenario on one model.
type cell struct {
	tier                 string
	pass, trials, infra  int
	calls, failed, input int
	uncached, output     int
	loose, hinted        int
	reason               string // the first failure's reason
}

type table struct {
	models, scenarios []string
	cells             map[string]*cell // scenario + "/" + model
}

func tabulate(records []record) table {
	t := table{cells: map[string]*cell{}}
	for i := range records {
		r := &records[i]
		if !slices.Contains(t.models, r.Model) {
			t.models = append(t.models, r.Model)
		}
		if !slices.Contains(t.scenarios, r.Scenario) {
			t.scenarios = append(t.scenarios, r.Scenario)
		}
		c := t.cells[r.Scenario+"/"+r.Model]
		if c == nil {
			c = &cell{tier: r.Tier}
			t.cells[r.Scenario+"/"+r.Model] = c
		}
		if r.Infra {
			c.infra++
			continue
		}
		c.trials++
		if r.Pass {
			c.pass++
		} else if c.reason == "" {
			c.reason = r.Reason
		}
		c.calls += r.Calls
		c.failed += r.Failed
		c.input += r.Input
		c.uncached += r.Uncached
		c.output += r.Output
		c.loose += r.Loose
		c.hinted += r.Hinted
	}
	return t
}

// wilson is the 95% Wilson interval of k passes in n trials, in percent.
func wilson(k, n int) (lo, hi float64) {
	if n == 0 {
		return 0, 100
	}
	const z = 1.96
	p, fn := float64(k)/float64(n), float64(n)
	d := 1 + z*z/fn
	mid := (p + z*z/(2*fn)) / d
	half := z * math.Sqrt(p*(1-p)/fn+z*z/(4*fn*fn)) / d
	return 100 * math.Max(0, mid-half), 100 * math.Min(1, mid+half)
}

func rate(k, n int) string {
	if n == 0 {
		return "-"
	}
	lo, hi := wilson(k, n)
	return fmt.Sprintf("%d/%d %.0f%% [%.0f-%.0f]", k, n, 100*float64(k)/float64(n), lo, hi)
}

// report is the text of report.txt: a pass table per tier, a summary per
// model, what the results say about each scenario's tier, and the costs.
func report(records []record) string {
	t := tabulate(records)
	var b strings.Builder
	tab := func(write func(w *tabwriter.Writer)) {
		w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
		write(w)
		w.Flush()
	}
	for _, tier := range tiers {
		names := t.inTier(tier)
		if len(names) == 0 {
			continue
		}
		fmt.Fprintf(&b, "%s: %s\n", tier, tierAbout[tier])
		tab(func(w *tabwriter.Writer) {
			fmt.Fprintf(w, "scenario\t%s\n", strings.Join(t.models, "\t"))
			for _, name := range names {
				row := make([]string, 0, 1+len(t.models))
				row = append(row, name)
				for _, m := range t.models {
					c := t.cells[name+"/"+m]
					s := fmt.Sprintf("%d/%d", c.pass, c.trials)
					if c.infra > 0 {
						s += fmt.Sprintf(" (+%d infra)", c.infra)
					}
					row = append(row, s)
				}
				fmt.Fprintln(w, strings.Join(row, "\t"))
			}
		})
		b.WriteString("\n")
	}

	b.WriteString("per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)\n")
	tab(func(w *tabwriter.Writer) {
		var head []string
		for _, tier := range tiers {
			if len(t.inTier(tier)) > 0 {
				head = append(head, tier)
			}
		}
		fmt.Fprintf(w, "model\t%s\n", strings.Join(head, "\t"))
		for _, m := range t.models {
			row := make([]string, 0, 1+len(head))
			row = append(row, m)
			for _, tier := range head {
				pass, trials, every, cells := 0, 0, 0, 0
				for _, name := range t.inTier(tier) {
					c := t.cells[name+"/"+m]
					pass, trials = pass+c.pass, trials+c.trials
					if c.trials > 0 {
						cells++
						if c.pass == c.trials {
							every++
						}
					}
				}
				row = append(row, fmt.Sprintf("%s, every trial %d/%d", rate(pass, trials), every, cells))
			}
			fmt.Fprintln(w, strings.Join(row, "\t"))
		}
	})

	if notes := t.notes(); len(notes) > 0 {
		b.WriteString("\nwhat the results say about the tiers\n")
		for _, n := range notes {
			b.WriteString("- " + n + "\n")
		}
	}

	b.WriteString("\nper trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint\n")
	tab(func(w *tabwriter.Writer) {
		fmt.Fprintf(w, "scenario\t%s\n", strings.Join(t.models, "\t"))
		for _, name := range t.scenarios {
			row := make([]string, 0, 1+len(t.models))
			row = append(row, name)
			for _, m := range t.models {
				row = append(row, t.cells[name+"/"+m].costs())
			}
			fmt.Fprintln(w, strings.Join(row, "\t"))
		}
	})
	return b.String()
}

func (t table) inTier(tier string) []string {
	var out []string
	for _, name := range t.scenarios {
		if t.cells[name+"/"+t.models[0]] != nil && t.cells[name+"/"+t.models[0]].tier == tier {
			out = append(out, name)
		}
	}
	return out
}

// notes says where a scenario's results contradict its tier: a regression
// that failed, a capability that every model passed every time, and one
// that no model ever passed, which usually means a broken check.
func (t table) notes() []string {
	var out []string
	for _, name := range t.scenarios {
		pass, trials, failing := 0, 0, []string{}
		var reason string
		for _, m := range t.models {
			c := t.cells[name+"/"+m]
			pass, trials = pass+c.pass, trials+c.trials
			if c.pass < c.trials {
				failing = append(failing, m)
				if reason == "" {
					reason = c.reason
				}
			}
		}
		if trials == 0 {
			continue
		}
		switch tier := t.cells[name+"/"+t.models[0]].tier; {
		case tier == tierRegression && pass < trials:
			out = append(out, fmt.Sprintf("%s (regression) failed on %s: %s", name, strings.Join(failing, ", "), cut(reason, 200)))
		case tier == tierCapability && pass == trials && len(t.models) > 1:
			out = append(out, name+" (capability) passed every trial on every model: a candidate for regression")
		case pass == 0:
			out = append(out, fmt.Sprintf("%s never passed: check the scenario before the harness (%s)", name, cut(reason, 200)))
		default:
		}
	}
	return out
}

func (c *cell) costs() string {
	if c == nil || c.trials == 0 {
		return "-"
	}
	n := float64(c.trials)
	out := fmt.Sprintf("%.1f calls, %.1f failed, %.1fk in (%.1fk), %.1fk out", float64(c.calls)/n, float64(c.failed)/n, float64(c.input)/n/1000, float64(c.uncached)/n/1000, float64(c.output)/n/1000)
	if c.loose+c.hinted > 0 {
		out += fmt.Sprintf(", edit: %d loose, %d hinted", c.loose, c.hinted)
	}
	return out
}

func cut(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

// compare reads two runs' results.jsonl and compares them on the scenarios
// and models both ran, one cell (a scenario on a model) at a time. Pairing
// by cell takes away the differences between scenarios and between
// models, which are larger than most harness changes. The sign test asks
// whether cells moved up more often than down by chance.
func compare(a, b []record, nameA, nameB string) string {
	ta, tb := tabulate(a), tabulate(b)
	var out strings.Builder
	fmt.Fprintf(&out, "%s -> %s, cells both ran (a scenario on a model)\n", nameA, nameB)
	w := tabwriter.NewWriter(&out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "scenario\tmodel\tbefore\tafter")
	up, down, same := 0, 0, 0
	for _, name := range ta.scenarios {
		for _, m := range ta.models {
			ca, cb := ta.cells[name+"/"+m], tb.cells[name+"/"+m]
			if ca == nil || cb == nil || ca.trials == 0 || cb.trials == 0 {
				continue
			}
			ra, rb := float64(ca.pass)/float64(ca.trials), float64(cb.pass)/float64(cb.trials)
			switch {
			case rb > ra:
				up++
			case rb < ra:
				down++
			default:
				same++
				continue
			}
			fmt.Fprintf(w, "%s\t%s\t%d/%d\t%d/%d\n", name, m, ca.pass, ca.trials, cb.pass, cb.trials)
		}
	}
	w.Flush()
	fmt.Fprintf(&out, "\n%d cells up, %d down, %d the same; sign test p = %.3f (two-sided)\n", up, down, same, signTest(up, down))
	if up+down < 6 {
		out.WriteString("fewer than 6 cells moved: too few to tell a change from noise\n")
	}
	return out.String()
}

// signTest is the two-sided exact binomial p of a split at least as
// uneven as up against down, with even odds.
func signTest(up, down int) float64 {
	n, k := up+down, min(up, down)
	if n == 0 {
		return 1
	}
	p := 0.0
	for i := 0; i <= k; i++ {
		p += binom(n, i)
	}
	p = 2 * p / math.Pow(2, float64(n))
	return math.Min(1, p)
}

func binom(n, k int) float64 {
	r := 1.0
	for i := 1; i <= k; i++ {
		r = r * float64(n-k+i) / float64(i)
	}
	return r
}

func writeRecords(dir string, records []record) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var b strings.Builder
	for i := range records {
		data, _ := json.Marshal(records[i])
		b.Write(data)
		b.WriteByte('\n')
	}
	return os.WriteFile(filepath.Join(dir, "results.jsonl"), []byte(b.String()), 0o644)
}
