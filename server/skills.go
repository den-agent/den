package server

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/den-agent/harness/sandbox"
	"github.com/den-agent/harness/skills"
)

// SkillDir is where the turn's skills are mounted in the sandbox, one
// directory per skill.
const SkillDir = "/skills"

// checkSkills checks a turn's skill references before anything is
// fetched. It returns what is wrong, or "" if nothing is.
func (s *Server) checkSkills(refs []skills.Ref) string {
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
	return ""
}

// openSkills opens the turn's skills in the order the turn lists them. A
// skill that needs a command this sandbox does not have is left out. So is
// one that cannot be opened (its fetch failed, or its bundle is bad): the
// turn goes on without it, as it does without a source that is down, and
// failed holds why, by name, for the caller. The model is not told, since
// a skill it never saw is not one it can miss.
func (s *Server) openSkills(ctx context.Context, log *slog.Logger, refs []skills.Ref) (out []skills.Skill, failed map[string]string, err error) {
	for _, r := range refs {
		sk, oerr := s.cfg.Skills.Open(ctx, r)
		if oerr != nil {
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			log.WarnContext(ctx, "skill left out", "skill", r.Name, "error", oerr)
			if failed == nil {
				failed = map[string]string{}
			}
			failed[r.Name] = oerr.Error()
			continue
		}
		if missing := s.missing(sk.Requires()); missing != "" {
			log.InfoContext(ctx, "skill left out", "skill", sk.Name, "missing", missing)
			continue
		}
		out = append(out, sk)
	}
	return out, failed, nil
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

func skillMounts(list []skills.Skill) []sandbox.Mount {
	out := make([]sandbox.Mount, 0, len(list))
	for _, sk := range list {
		out = append(out, sandbox.Mount{Host: sk.Dir, Path: SkillDir + "/" + sk.Name})
	}
	return out
}

// skillsSection returns the system prompt's section about the turn's
// skills, which comes after the tools. It depends only on the skills, so it
// is the same on every turn that sends the same list.
//
// The descriptions fill at most budget bytes, in the turn's order; the
// skills after that are listed by name only. A description is never cut,
// since it is all the model has to choose a skill by.
func skillsSection(list []skills.Skill, budget int) string {
	if len(list) == 0 {
		return ""
	}
	var lines, rest []string
	used := 0
	for _, sk := range list {
		line := fmt.Sprintf("%s: %s", sk.Name, strings.Join(strings.Fields(sk.Description), " "))
		if len(rest) > 0 || used+len(line)+2 > budget {
			rest = append(rest, sk.Name)
			continue
		}
		used += len(line) + 3
		lines = append(lines, line)
	}
	return render("skills.tmpl", map[string]any{"Dir": SkillDir, "Lines": lines, "Rest": strings.Join(rest, ", ")})
}
