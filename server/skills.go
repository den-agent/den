package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"go.opentelemetry.io/otel/trace"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/sandbox"
	"github.com/den-agent/harness/skills"
	"github.com/den-agent/harness/telemetry"
)

// SkillDir is where the turn's skills are mounted in the sandbox, one
// directory per skill, or per group (agent.SkillPath).
const SkillDir = agent.SkillDir

// checkSkills checks a turn's skills. It returns what is wrong, or "" if
// nothing is.
func (s *Server) checkSkills(refs []api.Skill) string {
	if len(refs) > 0 && s.cfg.Skills == nil {
		return "this runtime has no skill store, so it takes no skills"
	}
	seen := map[string]bool{}
	for _, r := range refs {
		if problem := s.cfg.Skills.Check(r); problem != "" {
			return problem
		}
		if seen[r.Name] {
			return fmt.Sprintf("two skills named %q", r.Name)
		}
		seen[r.Name] = true
	}
	// A group's skills are mounted in SkillDir/group, so no skill may be
	// mounted there itself.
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

// chosenLeftOut says which skill the newest user message chose could not
// be opened, or "": the turn is refused rather than run without it, since
// the user asked for it.
func chosenLeftOut(chosen []string, failed map[string]string) string {
	for _, name := range chosen {
		if why, ok := failed[name]; ok {
			return fmt.Sprintf("the skill %q, which the newest user message chooses, could not be opened: %s", name, why)
		}
	}
	return ""
}

// fetchSkills fetches, at once, the turn's skills that the store lacks
// and that have a URL. It returns the digests the store still lacks, in
// the turn's order, and why the fetches of some failed, for the refusal: the
// caller can still upload those.
func (s *Server) fetchSkills(ctx context.Context, log *slog.Logger, refs []api.Skill) (missing []string, why string) {
	have := make([]bool, len(refs))
	errs := make([]error, len(refs))
	var wg sync.WaitGroup
	for i, r := range refs {
		if have[i] = s.cfg.Skills.Has(r.Digest); have[i] || r.URL == "" {
			continue
		}
		wg.Go(func() { errs[i] = s.cfg.Skills.Fetch(ctx, r) })
	}
	wg.Wait()
	var reasons strings.Builder
	for i, r := range refs {
		if have[i] || (r.URL != "" && errs[i] == nil) {
			continue
		}
		missing = append(missing, r.Digest)
		if errs[i] != nil {
			log.WarnContext(ctx, "skill not fetched", "skill", r.Name, "error", errs[i])
			fmt.Fprintf(&reasons, "; skill %s: %v", r.Name, errs[i])
		}
	}
	return missing, reasons.String()
}

// openSkills opens the turn's skills in the order the turn lists them. A
// skill that cannot be opened (its SKILL.md names another skill, or it was
// evicted since it was fetched or uploaded) is left out, and so is one that
// needs a command this sandbox does not have: the turn goes on without it,
// and failed holds why, by name, for the caller. The model is not told,
// since a skill it never saw is not one it can miss.
func (s *Server) openSkills(ctx context.Context, log *slog.Logger, refs []api.Skill) (out []skills.Skill, failed map[string]string) {
	for _, r := range refs {
		sk, err := s.cfg.Skills.Open(r)
		if err == nil {
			if missing := s.missing(sk.Requires()); missing != "" {
				err = fmt.Errorf("it needs %s, which this image lacks", missing)
			}
		}
		if err != nil {
			log.WarnContext(ctx, "skill left out", "skill", r.Name, "error", err)
			if failed == nil {
				failed = map[string]string{}
			}
			failed[r.Name] = err.Error()
			continue
		}
		out = append(out, sk)
	}
	return out, failed
}

// addSkill takes a skill's bundle: POST /invocations, application/zstd.
func (s *Server) addSkill(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	trace.SpanFromContext(ctx).SetAttributes(telemetry.Invocation.String("skill"))
	if s.cfg.Skills == nil {
		refuse(ctx, w, api.CodeBadRequest, "this runtime has no skill store, so it takes no skills")
		return
	}
	digest, err := s.cfg.Skills.Add(ctx, http.MaxBytesReader(w, r.Body, s.cfg.Skills.MaxBundle()+1))
	switch {
	case errors.Is(err, skills.ErrTooLarge), errors.As(err, new(*http.MaxBytesError)):
		refuse(ctx, w, api.CodeTooLarge, err.Error())
	case err != nil:
		refuse(ctx, w, api.CodeBadRequest, err.Error())
	default:
		answer(w, api.Added{Digest: digest})
	}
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

// skillMounts mounts each skill at its agent.SkillPath.
func skillMounts(list []skills.Skill) []sandbox.Mount {
	out := make([]sandbox.Mount, 0, len(list))
	for _, sk := range list {
		out = append(out, sandbox.Mount{Host: sk.Dir, Path: agent.SkillPath(sk.Name)})
	}
	return out
}

// catalog returns the catalog's line of each skill, "name: when", in the
// turn's order, and how many bytes they take in the system prompt.
func catalog(list []skills.Skill) (lines []string, size int) {
	for _, sk := range list {
		line := sk.Name + ": " + sk.When()
		lines = append(lines, line)
		size += len("- " + line + "\n")
	}
	return lines, size
}

// overBudget returns why the turn's skills do not fit in the catalog's
// budget, or "" if they do. Every skill a turn names is described in the
// system prompt or the turn is refused: a skill listed without its line is
// one a model does not look for (experiment 0012).
func overBudget(list []skills.Skill, budget int) string {
	if _, size := catalog(list); size > budget {
		return fmt.Sprintf("the skills' catalog is %.1fKB, over this runtime's %.1fKB: send fewer skills, or give them a shorter metadata.when", float64(size)/1024, float64(budget)/1024)
	}
	return ""
}

// skillsSection returns the system prompt's section about the turn's
// skills, which comes after the tools: one line per skill, its name and
// when to use it. It depends only on the skills, so it is the same on
// every turn that sends the same list.
func skillsSection(list []skills.Skill) string {
	if len(list) == 0 {
		return ""
	}
	lines, _ := catalog(list)
	grouped := slices.ContainsFunc(list, func(sk skills.Skill) bool { return skills.Group(sk.Name) != "" })
	return render("skills.tmpl", map[string]any{"Dir": SkillDir, "Lines": lines, "Grouped": grouped})
}
