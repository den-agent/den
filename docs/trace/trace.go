package trace

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The registry's files are read from here, relative to the module's root.
var registryDir = filepath.Join("docs", "registry")

// Out is what the docs site renders: the registry with its values filled
// in and the places in the code and tests that name each part.
type Out struct {
	Commit string    `json:"commit"`
	Groups []Group   `json:"groups"`
	Flows  []OutFlow `json:"flows"`
	Rules  []OutRule `json:"rules"`
}

// Group is a group of flows and rules.
type Group struct {
	ID    string `json:"id"    yaml:"id"`
	Title string `json:"title" yaml:"title"`
	Order int    `json:"-"     yaml:"order"` // where the group comes on the flows page
}

// OutFlow is a flow as the site shows it.
type OutFlow struct {
	ID      string  `json:"id"`
	Status  string  `json:"status"`
	Title   string  `json:"title"`
	Page    string  `json:"page"`
	Summary string  `json:"summary"`
	Code    []Ref   `json:"code"` // the functions that run part of it
	Tests   []Ref   `json:"tests"`
	Main    []OutPt `json:"main"`
	Alt     []OutPt `json:"alt"`
	Exc     []OutPt `json:"exc"`
}

// OutPt is a step or a branch.
type OutPt struct {
	ID     string   `json:"id"` // "3", "A2", "E4"
	At     int      `json:"at,omitempty"`
	Text   string   `json:"text"`
	Status string   `json:"status,omitempty"`
	Error  string   `json:"error,omitempty"`
	Stop   string   `json:"stop,omitempty"`
	Result string   `json:"result,omitempty"`
	Rules  []string `json:"rules,omitempty"`
	Code   []Ref    `json:"code"`
	Tests  []Ref    `json:"tests"`
}

// OutRule is a rule as the site shows it.
type OutRule struct {
	ID     string `json:"id"`
	Status string `json:"status,omitempty"`
	Text   string `json:"text"`
	Code   []Ref  `json:"code"`
}

// Build reads the registry, the code, the tests and the pages under root,
// the module's root, and returns what the site shows and every problem.
func Build(root string) (out *Out, problems []string) {
	reg, problems := Load(filepath.Join(root, registryDir))
	if reg == nil {
		return nil, problems
	}
	sc, err := scanAll(root)
	if err != nil {
		return nil, []string{err.Error()}
	}
	bad := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	problems = append(problems, sc.unknown...)

	dirs := map[string]bool{"api": true, "agent": true}
	texts := allTexts(reg)
	for _, t := range texts {
		for _, m := range placeholder.FindAllStringSubmatch(t, -1) {
			dirs[m[1]] = true
		}
	}
	pkgs, err := newPackages(root, slices.Sorted(maps.Keys(dirs)))
	if err != nil {
		return nil, []string{err.Error()}
	}
	codes, err := pkgs.constants("api", "Code")
	if err != nil {
		bad("%v", err)
	}
	stops, err := pkgs.constants("agent", "Stop")
	if err != nil {
		bad("%v", err)
	}
	results, err := pkgs.jsonFields("api", "TurnResult")
	if err != nil {
		bad("%v", err)
	}
	fill := func(where, text string) string {
		return placeholder.ReplaceAllStringFunc(text, func(s string) string {
			m := placeholder.FindStringSubmatch(s)
			v, t, err := pkgs.value(m[1], m[2])
			if err != nil {
				bad("%s: %s: %v", where, s, err)
				return s
			}
			out, err := format(v, t, m[3])
			if err != nil {
				bad("%s: %s: %v", where, s, err)
				return s
			}
			return out
		})
	}

	out = &Out{Commit: commit(root), Groups: reg.Groups}

	// The registry itself.
	seen := map[string]bool{}
	groupSeen := map[string]bool{}
	for _, g := range reg.Groups {
		if groupSeen[g.ID] {
			bad("registry: two groups %s", g.ID)
		}
		groupSeen[g.ID] = true
	}
	for _, f := range reg.Flows {
		m := flowID.FindStringSubmatch(f.ID)
		switch {
		case m == nil:
			bad("registry: flow id %q is not F-GROUP-nn", f.ID)
		case reg.group(m[1]) == "":
			bad("registry: %s: no group %s", f.ID, m[1])
		case seen[f.ID]:
			bad("registry: two flows %s", f.ID)
		default:
		}
		seen[f.ID] = true
		if !slices.Contains([]string{StatusPlanned, StatusDone, StatusRetired}, f.Status) {
			bad("registry: %s: status %q", f.ID, f.Status)
		}
		if _, err := os.Stat(filepath.Join(root, pagesDir, f.Page+".mdx")); err != nil {
			bad("registry: %s: page %q is not a docs page", f.ID, f.Page)
		} else if f.Status == StatusDone && !slices.Contains(sc.pageFlow[filepath.Join(pagesDir, f.Page+".mdx")], f.ID) {
			bad("registry: %s: its page %s does not show it with <Flow id=%q />", f.ID, f.Page, f.ID)
		}
		if len(f.Main) == 0 {
			bad("registry: %s: no main steps", f.ID)
		}
		for _, set := range []map[string]Branch{f.Alt, f.Exc} {
			for id, b := range set {
				where := f.ID + " " + id
				if !branchID.MatchString(id) {
					bad("registry: %s: not a branch id", where)
				}
				if _, ok := f.Main[b.At]; !ok {
					bad("registry: %s: at %d is not a main step", where, b.At)
				}
				if b.Error != "" && !codes[b.Error] {
					bad("registry: %s: error %q is no api.Code*", where, b.Error)
				}
				if b.Stop != "" && !stops[b.Stop] {
					bad("registry: %s: stop %q is no agent.Stop*", where, b.Stop)
				}
				if b.Result != "" && !results[b.Result] {
					bad("registry: %s: result %q is no field of api.TurnResult", where, b.Result)
				}
				for _, r := range b.Rules {
					if reg.rule(r) == nil {
						bad("registry: %s: no rule %s", where, r)
					}
				}
			}
		}
		for id := range f.Alt {
			if !strings.HasPrefix(id, "A") {
				bad("registry: %s: alt %s is not A<n>", f.ID, id)
			}
		}
		for id := range f.Exc {
			if !strings.HasPrefix(id, "E") {
				bad("registry: %s: exc %s is not E<n>", f.ID, id)
			}
		}
	}
	for _, r := range reg.Rules {
		m := ruleID.FindStringSubmatch(r.ID)
		switch {
		case m == nil:
			bad("registry: rule id %q is not R-GROUP-nn", r.ID)
		case reg.group(m[1]) == "":
			bad("registry: %s: no group %s", r.ID, m[1])
		case seen[r.ID]:
			bad("registry: two rules %s", r.ID)
		default:
		}
		seen[r.ID] = true
	}
	for _, t := range texts {
		for _, id := range append(anyFlow.FindAllString(t, -1), anyRule.FindAllString(t, -1)...) {
			if !seen[id] {
				bad("registry: names %s, which it does not define", id)
			}
		}
	}

	// What the code, the tests and the pages name.
	byFlow := map[string]map[string][]Ref{} // flow -> mark -> code
	for _, m := range sc.code {
		f := reg.flow(m.flow)
		switch {
		case f == nil:
			bad("%s: names %s, which the registry does not define", m.ref, m.flow)
			continue
		case m.mark != "" && !f.has(m.mark):
			bad("%s: %s has no %s", m.ref, m.flow, m.mark)
			continue
		case f.Status == StatusRetired:
			bad("%s: names %s, which is retired", m.ref, m.flow)
		default:
		}
		if byFlow[m.flow] == nil {
			byFlow[m.flow] = map[string][]Ref{}
		}
		byFlow[m.flow][m.mark] = append(byFlow[m.flow][m.mark], m.ref)
	}
	testsOf := map[string]map[string][]Ref{}
	for _, m := range sc.tests {
		f := reg.flow(m.flow)
		switch {
		case f == nil:
			bad("%s: names %s, which the registry does not define", m.ref, m.flow)
			continue
		case m.mark != "" && !f.has(m.mark):
			bad("%s: %s has no %s", m.ref, m.flow, m.mark)
			continue
		default:
		}
		if testsOf[m.flow] == nil {
			testsOf[m.flow] = map[string][]Ref{}
		}
		testsOf[m.flow][m.mark] = append(testsOf[m.flow][m.mark], m.ref)
	}
	for _, m := range sc.loose {
		if reg.flow(m.flow) == nil {
			bad("%s: names %s, which the registry does not define", m.ref, m.flow)
		}
	}
	rulesAt := map[string][]Ref{}
	for _, r := range sc.rules {
		if reg.rule(r.id) == nil {
			bad("%s: names %s, which the registry does not define", r.ref, r.id)
			continue
		}
		rulesAt[r.id] = append(rulesAt[r.id], r.ref)
	}
	for _, page := range slices.Sorted(maps.Keys(sc.pageIDs)) {
		for _, id := range sc.pageIDs[page] {
			if !seen[id] {
				bad("%s: names %s, which the registry does not define", page, id)
			}
		}
	}

	// Each done flow is traced whole.
	for _, f := range reg.Flows {
		of := OutFlow{
			ID: f.ID, Status: f.Status, Title: f.Title, Page: f.Page, Summary: fill(f.ID, strings.TrimSpace(f.Summary)),
			Code: sortRefs(byFlow[f.ID][""]), Tests: sortRefs(testsOf[f.ID][""]),
		}
		if f.Status == StatusDone {
			if len(of.Code) == 0 {
				bad("%s: no function's doc comment names it", f.ID)
			}
			for _, mk := range f.marks() {
				if len(byFlow[f.ID][mk]) == 0 {
					bad("%s %s: not marked in the code", f.ID, markName(mk))
				}
			}
		}
		for _, n := range slices.Sorted(maps.Keys(f.Main)) {
			id := strconv.Itoa(n)
			of.Main = append(of.Main, OutPt{
				ID: id, Text: fill(f.ID+" "+id, f.Main[n]),
				Code: sortRefs(byFlow[f.ID][id]), Tests: sortRefs(testsOf[f.ID][id]),
			})
		}
		for _, set := range []struct {
			m   map[string]Branch
			out *[]OutPt
		}{{f.Alt, &of.Alt}, {f.Exc, &of.Exc}} {
			for _, id := range sortedBranches(set.m) {
				b := set.m[id]
				*set.out = append(*set.out, OutPt{
					ID: id, At: b.At, Text: fill(f.ID+" "+id, b.Text), Status: b.Status,
					Error: b.Error, Stop: b.Stop, Result: b.Result, Rules: b.Rules,
					Code: sortRefs(byFlow[f.ID][id]), Tests: sortRefs(testsOf[f.ID][id]),
				})
			}
		}
		out.Flows = append(out.Flows, of)
	}
	for _, r := range reg.Rules {
		out.Rules = append(out.Rules, OutRule{ID: r.ID, Status: r.Status, Text: fill(r.ID, r.Text), Code: sortRefs(rulesAt[r.ID])})
	}
	slices.Sort(problems)
	return out, slices.Compact(problems)
}

// Untested returns the exceptions of done flows that no test names.
func (o *Out) Untested() []string {
	var out []string
	for _, f := range o.Flows {
		if f.Status != StatusDone {
			continue
		}
		for _, e := range f.Exc {
			if e.Status != StatusRetired && len(e.Tests) == 0 {
				out = append(out, f.ID+" "+e.ID)
			}
		}
	}
	return out
}

func markName(m string) string {
	if _, err := strconv.Atoi(m); err == nil {
		return "step " + m
	}
	return m
}

func allTexts(r *Registry) []string {
	var out []string
	for _, f := range r.Flows {
		out = append(out, f.Summary)
		for _, t := range f.Main {
			out = append(out, t)
		}
		for _, b := range f.Alt {
			out = append(out, b.Text)
		}
		for _, b := range f.Exc {
			out = append(out, b.Text)
		}
	}
	for _, r := range r.Rules {
		out = append(out, r.Text)
	}
	return out
}

func sortRefs(refs []Ref) []Ref {
	refs = slices.Clone(refs)
	slices.SortFunc(refs, func(a, b Ref) int { return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line)) })
	refs = slices.Compact(refs)
	if refs == nil {
		return []Ref{}
	}
	return refs
}

// commit is the commit the code links point at: HEAD, or "main" outside a
// repository.
func commit(root string) string {
	cmd := exec.CommandContext(context.Background(), "git", "rev-parse", "HEAD")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return "main"
	}
	return strings.TrimSpace(string(out))
}
