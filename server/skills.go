package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/skills"
	"github.com/den-agent/harness/telemetry"
)

// SkillDir is where the skills the model loads are, in the sandbox, one
// directory per skill, or per group (agent.SkillPath).
const SkillDir = agent.SkillDir

// checkSkills checks a turn's skills. It returns what is wrong, or "" if
// nothing is.
func (s *Server) checkSkills(refs []api.Skill, sources []api.Source) string {
	if len(refs) > 0 && s.cfg.Skills == nil {
		return "this runtime has no skill store, so it takes no skills"
	}
	if len(refs) > 0 && slices.ContainsFunc(sources, func(src api.Source) bool { return src.Name == api.SkillSource }) {
		return fmt.Sprintf("source %q: the name is the one den asks the caller for skills' bundles by", api.SkillSource)
	}
	seen := map[string]bool{}
	for _, r := range refs {
		if problem := skills.Check(r); problem != "" {
			return problem
		}
		if seen[r.Name] {
			return fmt.Sprintf("two skills named %q", r.Name)
		}
		seen[r.Name] = true
	}
	// A group's skills are in SkillDir/group, so no skill may be there
	// itself.
	for _, r := range refs {
		if group := skills.Group(r.Name); seen[group] {
			return fmt.Sprintf("skill %q and the group of skill %q are both %s", group, r.Name, agent.SkillPath(group))
		}
	}
	return ""
}

// newestChosen returns the skills the history's newest user message
// chose (experiment 0023).
func newestChosen(history []agent.Message) []string {
	for _, m := range slices.Backward(history) {
		if m.Role == agent.RoleUser && !m.Notice {
			return m.Skills
		}
	}
	return nil
}

// chosenProblem says why the skills the newest user message chose cannot
// be used, or "": each must be one of the turn's skills, named once.
// Only the newest message is checked, as its memory is: an earlier
// message's skill may no longer be sent, and its conversation still runs.
func chosenProblem(chosen []string, refs []api.Skill) string {
	seen := map[string]bool{}
	for _, name := range chosen {
		switch {
		case seen[name]:
			return fmt.Sprintf("the newest user message chooses the skill %q twice", name)
		case !slices.ContainsFunc(refs, func(r api.Skill) bool { return r.Name == name }):
			return fmt.Sprintf("the newest user message chooses the skill %q, which the turn does not send", name)
		}
		seen[name] = true
	}
	return ""
}

// chosenLeftOut says which skill the newest user message chose was left
// out, or "": the turn is refused rather than run without it, since the
// user asked for it.
func chosenLeftOut(chosen []string, failed map[string]string) string {
	for _, name := range chosen {
		if why, ok := failed[name]; ok {
			return fmt.Sprintf("the skill %q, which the newest user message chooses, was left out: %s", name, why)
		}
	}
	return ""
}

// keepRunnable returns the turn's skills whose Requires the sandbox has,
// in the turn's order. One that needs a command the sandbox lacks is left
// out, and failed holds why, by name, for the caller. The model is not
// told, since a skill it never saw is not one it can miss.
func (s *Server) keepRunnable(ctx context.Context, log *slog.Logger, refs []api.Skill) (kept []api.Skill, failed map[string]string) {
	for _, r := range refs {
		if missing := s.missing(r.Requires); missing != "" {
			log.WarnContext(ctx, "skill left out", "skill", r.Name, "missing", missing)
			if failed == nil {
				failed = map[string]string{}
			}
			failed[r.Name] = fmt.Sprintf("it needs %s, which this image lacks", missing)
			continue
		}
		kept = append(kept, r)
	}
	return kept, failed
}

// missing returns the first command in cmds that the sandbox does not
// have, or "" if it has them all.
func (s *Server) missing(cmds []string) string {
	for _, c := range cmds {
		if _, ok := s.cfg.Sandbox.Commands[c]; ok {
			continue
		}
		if strings.Contains(c, "/") {
			return c
		}
		found := false
		for _, dir := range systemPath {
			if _, err := os.Stat(filepath.Join(dir, c)); err == nil {
				found = true
				break
			}
		}
		if !found {
			return c
		}
	}
	return ""
}

// catalog returns the catalog's line of each skill, "name: when", in the
// turn's order, and how many bytes they take in the system prompt.
func catalog(refs []api.Skill) (lines []string, size int) {
	for _, r := range refs {
		lines = append(lines, skills.CatalogLine(r))
		size += skills.CatalogBytes(r)
	}
	return lines, size
}

// overBudget returns why the turn's skills do not fit in the catalog's
// budget, or "" if they do. Every skill a turn names is described in the
// system prompt or the turn is refused: a skill listed without its line is
// one a model does not look for (experiment 0012).
func overBudget(refs []api.Skill, budget int) string {
	if _, size := catalog(refs); size > budget {
		return fmt.Sprintf("the skills' catalog is %.1fKB, over this runtime's %.1fKB: send fewer skills, or give them a shorter when", float64(size)/1024, float64(budget)/1024)
	}
	return ""
}

// skillsSection returns the system prompt's section about the turn's
// skills, which comes after the tools: one line per skill, its name and
// when to use it. It depends only on the skills, and whether some are a
// plugin's, so it is the same on every turn that sends the same list.
func skillsSection(refs []api.Skill, plugins bool) string {
	if len(refs) == 0 {
		return ""
	}
	lines, _ := catalog(refs)
	grouped := slices.ContainsFunc(refs, func(r api.Skill) bool { return skills.Group(r.Name) != "" })
	return render("skills.tmpl", map[string]any{"Dir": SkillDir, "Tool": agent.SkillTool, "Lines": lines, "Grouped": grouped, "Plugins": plugins})
}

// skillLoader loads a turn's skills as the model asks for them, with the
// skill tool: it gets a bundle the store lacks from a URL the caller
// gives, and places the skill in the turn's directory, which the sandbox
// mounts read-only at SkillDir. A skill is loaded once a turn; a load
// that failed is tried again when the model asks again.
type skillLoader struct {
	store   *skills.Store
	refs    map[string]api.Skill   // the turn's skills that were not left out, by name
	plugins map[string]*pluginLoad // the turn's plugins, by name: the group of their skills
	dir     string                 // the turn's directory, mounted at SkillDir
	b       *broker                // asks the caller for URLs; nil when the turn has no caller
	missing func(cmds []string) string
	log     *slog.Logger

	mu     sync.Mutex
	loads  map[string]*skillLoad // by name
	failed map[string]string     // why the last load of a skill failed, by name
}

type skillLoad struct {
	done chan struct{}
	sk   skills.Skill
	// in is the skill's directory in the sandbox, and vars what to fill in
	// its SKILL.md with, for a plugin's skill.
	in   string
	vars *strings.Replacer
	err  error
}

// errNoSkill is a load of a name the turn does not give.
var errNoSkill = errors.New("no such skill")

// load loads a skill, or waits for the load another call started.
func (l *skillLoader) load(ctx context.Context, name string) (*skillLoad, error) {
	ref, ok := l.refs[name]
	if !ok {
		return nil, errNoSkill
	}
	l.mu.Lock()
	ld := l.loads[name]
	if ld == nil {
		ld = &skillLoad{done: make(chan struct{}), in: agent.SkillPath(name)}
		l.loads[name] = ld
		l.mu.Unlock()
		if p := l.plugins[skills.Group(name)]; p != nil {
			ld.sk, ld.in, ld.vars, ld.err = l.placePluginSkill(ctx, p, ref)
		} else {
			ld.sk, ld.err = l.place(ctx, ref)
		}
		l.mu.Lock()
		if ld.err != nil {
			delete(l.loads, name)
			l.failed[name] = agent.Redact(ld.err.Error())
		} else {
			delete(l.failed, name)
		}
		l.mu.Unlock()
		close(ld.done)
		return ld, ld.err
	}
	l.mu.Unlock()
	select {
	case <-ld.done:
		return ld, ld.err
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

// place gets a skill's bundle if the store lacks it, opens it and places
// it in the turn's directory, in a span of its own.
func (l *skillLoader) place(ctx context.Context, ref api.Skill) (sk skills.Skill, err error) {
	ctx, span := telemetry.Start(ctx, "load skill", telemetry.SkillName.String(ref.Name), telemetry.SkillDigest.String(ref.Digest))
	defer func() { telemetry.End(span, err) }()
	cached := l.store.Has(ref.Digest)
	span.SetAttributes(telemetry.SkillCached.Bool(cached))
	if !cached {
		u, uerr := l.askURL(ctx, api.SkillSource, api.SkillURLTool, ref)
		if uerr != nil {
			return skills.Skill{}, uerr
		}
		if problem := l.store.CheckURL(u); problem != "" {
			return skills.Skill{}, fmt.Errorf("the caller's url for it: %s", problem)
		}
		if err = l.store.Fetch(ctx, ref, u); err != nil {
			return skills.Skill{}, err
		}
	}
	if sk, err = l.store.Open(ref); err != nil {
		return skills.Skill{}, err
	}
	if missing := l.missing(sk.Requires()); missing != "" {
		return skills.Skill{}, fmt.Errorf("it needs %s, which this image lacks", missing)
	}
	if err = skills.Place(sk, l.dir, strings.Replace(ref.Name, ":", "/", 1)); err != nil {
		return skills.Skill{}, err
	}
	return sk, nil
}

// askURL asks the caller where to fetch a bundle from: a call of src and
// tool (api.SkillSource and api.SkillURLTool for a skill's, the plugin
// ones for a plugin's) with ref as its input, in a span of its own. The
// caller's error is its words, which stay out of the span.
func (l *skillLoader) askURL(ctx context.Context, src, tool string, ref any) (u string, err error) {
	if l.b == nil {
		return "", errors.New("this runtime does not have its bundle, and the turn has no caller to ask for it")
	}
	ctx, span := telemetry.Start(ctx, "call "+src+" "+tool, telemetry.Source.String(src))
	defer span.End()
	input, err := json.Marshal(ref)
	if err != nil {
		return "", err
	}
	id, wait := l.b.send(ctx, src, tool, input, nil)
	res, err := l.b.wait(ctx, id, wait, nil)
	var out api.SkillURL // api.PluginURL is the same
	switch {
	case err != nil:
		telemetry.Fail(span, err)
		return "", err
	case res.Declined != nil:
		span.SetAttributes(telemetry.Declined.Bool(true))
		return "", fmt.Errorf("the caller declined to give its bundle: %s", cmp.Or(strings.TrimSpace(res.Declined.Reason), "no reason given"))
	case res.Error != "":
		telemetry.Fail(span, errToolFailed)
		return "", fmt.Errorf("the caller could not give its bundle: %s", res.Error)
	case json.Unmarshal(res.Output, &out) != nil || out.URL == "":
		err = errors.New("the caller answered without a url for its bundle")
		telemetry.Fail(span, err)
		return "", err
	}
	return out.URL, nil
}

// preload loads, before any command runs, the skills the history's earlier
// turns loaded: their SKILL.md is in the history, and the model may run
// their scripts without loading them again. A load that fails is in
// failed, as any other.
func (l *skillLoader) preload(ctx context.Context, history []agent.Message) {
	seen := map[string]bool{}
	var wg sync.WaitGroup
	again := func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		if _, ok := l.refs[name]; !ok {
			return
		}
		wg.Go(func() {
			if _, err := l.load(ctx, name); err != nil {
				l.log.WarnContext(ctx, "skill not loaded again", "skill", name, "error", agent.Redact(err.Error()))
			}
		})
	}
	for _, m := range history {
		if c := m.Compaction; c != nil { // the skills a compaction names, whose loads it replaced
			for _, name := range c.Skills {
				again(name)
			}
		}
		for _, c := range m.ToolCalls {
			var in skillInput
			if c.Name == agent.SkillTool && json.Unmarshal([]byte(c.Input), &in) == nil {
				again(in.Name)
			}
		}
	}
	wg.Wait()
}

// skillErrors returns why the turn's skills that failed to load did, by
// name.
func (l *skillLoader) skillErrors() map[string]string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.failed) == 0 {
		return nil
	}
	return maps.Clone(l.failed)
}

type skillInput struct {
	Name string `json:"name" jsonschema:"The skill's name, as <skills> lists it"`
}

// maxShownSkill is the most of a SKILL.md the skill tool shows. The rest
// is in the file, which the model reads with bash.
const maxShownSkill = 64 << 10

// tool is the skill tool.
func (l *skillLoader) tool() agent.Tool {
	return agent.NewTool(agent.SkillTool,
		"Load one of the skills listed in <skills>. The result is its SKILL.md.",
		func(ctx context.Context, in skillInput) (string, error) {
			ld, err := l.load(ctx, in.Name)
			switch {
			case errors.Is(err, errNoSkill):
				return "", errors.New(msgNoSkill(in.Name))
			case err != nil:
				l.log.WarnContext(ctx, "skill not loaded", "skill", in.Name, "error", agent.Redact(err.Error()))
				return "", errors.New(msgSkillNotLoaded(in.Name, err))
			}
			data, err := os.ReadFile(filepath.Join(ld.sk.Dir, "SKILL.md"))
			if err != nil {
				return "", errors.New(msgSkillNotLoaded(in.Name, err))
			}
			content := string(data)
			if ld.vars != nil {
				content = ld.vars.Replace(content)
			}
			return msgSkillLoaded(ld.in, content), nil
		})
}

// Messages the skill tool shows the model.

func msgNoSkill(name string) string {
	return fmt.Sprintf("no skill %q in this conversation; the skills are the ones <skills> lists", name)
}

func msgSkillNotLoaded(name string, err error) string {
	return fmt.Sprintf("the skill %s could not be loaded: %v", name, err)
}

// msgSkillLoaded is a loaded skill's SKILL.md, after where its files are.
// A SKILL.md over maxShownSkill is cut, and the rest is in the file.
func msgSkillLoaded(dir, content string) string {
	head := fmt.Sprintf("[loaded into %s; the paths in its SKILL.md are relative to it]\n", dir)
	if len(content) > maxShownSkill {
		cut := strings.LastIndexByte(content[:maxShownSkill], '\n') + 1
		lines := strings.Count(content[:cut], "\n")
		return head + content[:cut] + fmt.Sprintf("[SKILL.md goes on after line %d: read the rest in %s/SKILL.md]", lines, dir)
	}
	return head + strings.TrimSuffix(content, "\n")
}
