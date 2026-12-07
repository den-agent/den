// Package trace keeps docs/registry/, the code, the tests and the
// docs pages in step: every flow id they name exists, every step and branch
// of a done flow is marked in the code, and the values the registry names
// are read from the code. docs/registry/README.md has the conventions.
package trace

import (
	"bytes"
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"

	"go.yaml.in/yaml/v3"
)

// Registry is every file of docs/registry/, read together.
type Registry struct {
	Groups []Group `yaml:"groups"`
	Flows  []Flow  `yaml:"flows"`
	Rules  []Rule  `yaml:"rules"`
}

// Flow is one flow: a main flow of numbered steps, and its branches.
type Flow struct {
	ID      string            `yaml:"id"`
	Status  string            `yaml:"status"`
	Title   string            `yaml:"title"`
	Page    string            `yaml:"page"`
	Summary string            `yaml:"summary"`
	Main    map[int]string    `yaml:"main"`
	Alt     map[string]Branch `yaml:"alt"`
	Exc     map[string]Branch `yaml:"exc"`
}

// Branch is an alternate (A1) or an exception (E1) of a flow.
type Branch struct {
	At     int      `yaml:"at"`
	Text   string   `yaml:"text"`
	Status string   `yaml:"status"`
	Error  string   `yaml:"error"`
	Stop   string   `yaml:"stop"`
	Result string   `yaml:"result"`
	Rules  []string `yaml:"rules"`
}

// Rule is a limit or an invariant, with why it holds.
type Rule struct {
	ID     string `yaml:"id"`
	Status string `yaml:"status"`
	Text   string `yaml:"text"`
}

// Status values.
const (
	StatusPlanned = "planned"
	StatusDone    = "done"
	StatusRetired = "retired"
)

var (
	flowID   = regexp.MustCompile(`^F-([A-Z]+)-\d{2}$`)
	ruleID   = regexp.MustCompile(`^R-([A-Z]+)-\d{2}$`)
	branchID = regexp.MustCompile(`^[AE][1-9]\d*$`)
)

// Load reads every file of the registry in dir (*.yaml), each with its own
// groups, flows and rules. A file that does not parse is a problem; the
// others are still read.
func Load(dir string) (reg *Registry, problems []string) {
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, []string{err.Error()}
	}
	var all Registry
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		var r Registry
		dec := yaml.NewDecoder(bytes.NewReader(data))
		dec.KnownFields(true)
		if err := dec.Decode(&r); err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", path, err))
			continue
		}
		all.Groups = append(all.Groups, r.Groups...)
		all.Flows = append(all.Flows, r.Flows...)
		all.Rules = append(all.Rules, r.Rules...)
	}
	slices.SortStableFunc(all.Groups, func(a, b Group) int { return cmp.Compare(a.Order, b.Order) })
	return &all, problems
}

// group returns the title of the group with id, or "".
func (r *Registry) group(id string) string {
	for _, g := range r.Groups {
		if g.ID == id {
			return g.Title
		}
	}
	return ""
}

// flow returns the flow with id, or nil.
func (r *Registry) flow(id string) *Flow {
	for i := range r.Flows {
		if r.Flows[i].ID == id {
			return &r.Flows[i]
		}
	}
	return nil
}

// rule returns the rule with id, or nil.
func (r *Registry) rule(id string) *Rule {
	for i := range r.Rules {
		if r.Rules[i].ID == id {
			return &r.Rules[i]
		}
	}
	return nil
}

// has says whether the flow has the step or branch mark ("3", "A2", "E4").
func (f *Flow) has(mark string) bool {
	if n, err := strconv.Atoi(mark); err == nil {
		_, ok := f.Main[n]
		return ok
	}
	if _, ok := f.Alt[mark]; ok {
		return true
	}
	_, ok := f.Exc[mark]
	return ok
}

// marks returns every step and live branch of the flow, in order.
func (f *Flow) marks() []string {
	var out []string
	for _, n := range slices.Sorted(maps.Keys(f.Main)) {
		out = append(out, strconv.Itoa(n))
	}
	for _, set := range []map[string]Branch{f.Alt, f.Exc} {
		for _, id := range sortedBranches(set) {
			if set[id].Status != StatusRetired {
				out = append(out, id)
			}
		}
	}
	return out
}

// sortedBranches returns a branch map's ids by number: A2 before A10.
func sortedBranches(set map[string]Branch) []string {
	ids := slices.Collect(maps.Keys(set))
	slices.SortFunc(ids, func(a, b string) int {
		na, _ := strconv.Atoi(a[1:])
		nb, _ := strconv.Atoi(b[1:])
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(na, nb))
	})
	return ids
}
