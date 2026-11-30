// Package docs checks the records of experiments and eval runs in
// docs/experiments and generates their index, docs/runs.md. See
// docs/experiments/README.md.
//
//	go test ./docs           # fails when an id is wrong or runs.md is stale
//	go test ./docs -update   # rewrites runs.md
package docs

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite runs.md")

type experiment struct {
	dir, number, title, status string
	runs                       []string // the rows of its results.md
	cited                      []string // the runs its Results section names
}

type run struct {
	id, date, what, folder string
}

var (
	runID   = regexp.MustCompile(`^E(\d{4}|-suite)-r(\d+)$`)
	cited   = regexp.MustCompile(`\bE(?:\d{4}|-suite)-r\d+\b`)
	heading = regexp.MustCompile(`^# (\d{4}) (.+)$`)
	status  = regexp.MustCompile(`^Status: (proposed|accepted|rejected)\b`)
	span    = regexp.MustCompile(`\bE(\d{4}|-suite)-r(\d+)(?: to E(?:\d{4}|-suite)-r(\d+))?\b`)
)

func TestRuns(t *testing.T) {
	exps, runs, problems := read("experiments")
	known := map[string]string{} // id -> folder
	for _, r := range runs {
		known[r.id] = r.folder
	}
	// A run's records, runs/<id>.jsonl, sit in the folder of its row.
	for _, file := range glob(t, "experiments/*/runs/*") {
		folder := filepath.Base(filepath.Dir(filepath.Dir(file)))
		id, ok := strings.CutSuffix(filepath.Base(file), ".jsonl")
		if !ok || known[id] != folder {
			problems = append(problems, fmt.Sprintf("%s: not <id>.jsonl for a run in %s/results.md", file, folder))
		}
	}
	// Every run id cited anywhere in the docs must exist.
	for _, file := range append(glob(t, "experiments/*/*.md"), "../ARCHITECTURE.md", "../README.md", "checklist.md", "deploy.md", "eval.md", "../CONTRIBUTING.md", "../examples/shopnexus.md") {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for _, id := range cited.FindAllString(string(data), -1) {
			if known[id] == "" {
				problems = append(problems, fmt.Sprintf("%s cites %s, which is not in any results.md", file, id))
			}
		}
	}
	for _, p := range problems {
		t.Error(p)
	}

	want := index(exps, runs)
	if *update {
		if err := os.WriteFile("runs.md", []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if got, _ := os.ReadFile("runs.md"); string(got) != want {
		t.Error("runs.md is stale: run go test ./docs -update")
	}
}

// read collects the experiments and the run rows of every results.md
// under dir.
func read(dir string) ([]experiment, []run, []string) {
	var exps []experiment
	var runs []run
	var problems []string
	entries, _ := os.ReadDir(dir)
	seen := map[string]string{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		folder := e.Name()
		a := experiment{dir: folder}
		if folder != "suite" {
			data, err := os.ReadFile(filepath.Join(dir, folder, "README.md"))
			lines := strings.Split(string(data), "\n")
			if err != nil || len(lines) < 2 {
				problems = append(problems, folder+": no README.md with a heading and a status")
				continue
			}
			h, s := heading.FindStringSubmatch(lines[0]), status.FindStringSubmatch(lines[1])
			if h == nil || s == nil || !strings.HasPrefix(folder, h[1]+"-") {
				problems = append(problems, folder+`: README.md must start with "# NNNN Title" matching the folder, then "Status: ..."`)
				continue
			}
			a.number, a.title, a.status = h[1], h[2], s[1]
			a.cited = resultsCites(string(data))
		}
		data, err := os.ReadFile(filepath.Join(dir, folder, "results.md"))
		if err == nil {
			rows, errs := table(folder, string(data))
			problems = append(problems, errs...)
			for i, r := range rows {
				if prev, dup := seen[r.id]; dup {
					problems = append(problems, fmt.Sprintf("%s: %s is also in %s", folder, r.id, prev))
				}
				seen[r.id] = folder
				if n, _ := strconv.Atoi(runID.FindStringSubmatch(r.id)[2]); n != i+1 {
					problems = append(problems, fmt.Sprintf("%s: %s is row %d; runs count up from r1", folder, r.id, i+1))
				}
				a.runs = append(a.runs, r.id)
				runs = append(runs, r)
			}
		}
		if folder != "suite" {
			for _, id := range a.runs {
				if !slices.Contains(a.cited, id) {
					problems = append(problems, fmt.Sprintf("%s: the Results section of README.md does not name %s", folder, id))
				}
			}
			exps = append(exps, a)
		}
	}
	return exps, runs, problems
}

// resultsCites returns the run ids named in an experiment's Results
// section, in order. A range ("E0001-r1 to E0001-r4") names the runs
// between. A section
// that starts "Not measured" names none.
func resultsCites(readme string) []string {
	_, section, _ := strings.Cut(readme, "\n## Results\n")
	section, _, _ = strings.Cut(section, "\n## ")
	if strings.HasPrefix(strings.TrimSpace(section), "Not measured") {
		return nil // the ids are the plan's baseline
	}
	var out []string
	add := func(id string) {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	for _, m := range span.FindAllStringSubmatch(section, -1) {
		if m[3] == "" {
			add(m[0])
			continue
		}
		from, _ := strconv.Atoi(m[2])
		to, _ := strconv.Atoi(m[3])
		for n := from; n <= to; n++ {
			add(fmt.Sprintf("E%s-r%d", m[1], n))
		}
	}
	return out
}

// table reads the rows of the run table: the one whose header starts with
// Run, Date, What.
func table(folder, text string) ([]run, []string) {
	var rows []run
	var problems []string
	in := false
	for line := range strings.SplitSeq(text, "\n") {
		if !strings.HasPrefix(line, "|") {
			in = false
			continue
		}
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		if len(cells) >= 3 && cells[0] == "Run" && cells[1] == "Date" && cells[2] == "What" {
			in = true
			continue
		}
		if !in || strings.HasPrefix(cells[0], "---") {
			continue
		}
		m := runID.FindStringSubmatch(cells[0])
		if m == nil || len(cells) < 3 {
			problems = append(problems, fmt.Sprintf("%s: bad run row %q", folder, line))
			continue
		}
		if want := strings.TrimPrefix(m[1], "-"); !strings.HasPrefix(folder, want) {
			problems = append(problems, fmt.Sprintf("%s: %s belongs in the folder of %s", folder, cells[0], want))
		}
		rows = append(rows, run{cells[0], cells[1], cells[2], folder})
	}
	return rows, problems
}

func index(exps []experiment, runs []run) string {
	var b strings.Builder
	b.WriteString("# Experiments and runs\n\n")
	b.WriteString("Generated by `go test ./docs -update` from `docs/experiments`; do not edit. The numbers are in each run's `results.md`; elsewhere a run is cited by its id. How to record a run: [experiments/README.md](experiments/README.md).\n\n")
	b.WriteString("## Experiments\n\n| Experiment | Change | Status | Runs |\n|---|---|---|---|\n")
	for _, a := range exps {
		fmt.Fprintf(&b, "| [%s](experiments/%s/) | %s | %s | %s |\n", a.number, a.dir, a.title, a.status, cmpOr(strings.Join(a.cited, ", "), "not measured"))
	}
	b.WriteString("\n## Runs\n\n| Run | Date | Experiment | What |\n|---|---|---|---|\n")
	slices.SortStableFunc(runs, func(x, y run) int { return strings.Compare(x.date, y.date) })
	for _, r := range runs {
		label := r.folder
		if label != "suite" {
			label = label[:4]
		}
		fmt.Fprintf(&b, "| [%s](experiments/%s/results.md) | %s | %s | %s |\n", r.id, r.folder, r.date, label, r.what)
	}
	return b.String()
}

func glob(t *testing.T, pattern string) []string {
	files, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func cmpOr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
