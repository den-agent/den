package runtime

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
		if problem := skills.CheckRef(r); problem != "" {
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
// skill that needs a command this sandbox does not have is left out.
func (s *Server) openSkills(ctx context.Context, log *slog.Logger, refs []skills.Ref) ([]skills.Skill, error) {
	var out []skills.Skill
	for _, r := range refs {
		sk, err := s.cfg.Skills.Open(ctx, r)
		if err != nil {
			return nil, err
		}
		if missing := s.missing(sk.Requires()); missing != "" {
			log.Info("skill left out", "skill", sk.Name, "missing", missing)
			continue
		}
		out = append(out, sk)
	}
	return out, nil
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
	var out []sandbox.Mount
	for _, sk := range list {
		out = append(out, sandbox.Mount{Host: sk.Dir, Path: SkillDir + "/" + sk.Name})
	}
	return out
}

// skillsSection returns the system prompt's section about the turn's
// skills, which comes after the tools. It depends only on the skills, so it
// is the same on every turn that sends the same list.
func skillsSection(list []skills.Skill, max int) string {
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	p("<skills>")
	p("Skills are instructions, with scripts and files, for particular kinds of task, each a directory in %s.", SkillDir)
	p("- When a task fits a skill's description, read its SKILL.md before you start (`cat %s/<name>/SKILL.md`) and follow it. A path in it is relative to the skill's directory. Open the other files it points to only when you need them.", SkillDir)
	p("- What you read of a skill stays in this conversation: do not read it again.")
	p("- %s is read-only: write what you make in /workspace.", SkillDir)
	p("- Where a skill and the instructions above disagree, the instructions above win.")
	p("")
	for i, sk := range list {
		if i == max {
			break
		}
		p("- %s: %s", sk.Name, strings.Join(strings.Fields(sk.Description), " "))
	}
	if len(list) > max {
		var names []string
		for _, sk := range list[max:] {
			names = append(names, sk.Name)
		}
		p("")
		p("%d more skills, by name only: %s. `rg -il '<word>' %s/*/SKILL.md` finds those that mention a word; `head -n 5 %s/<name>/SKILL.md` shows one's description.", len(names), strings.Join(names, ", "), SkillDir, SkillDir)
	}
	b.WriteString("</skills>")
	return b.String()
}
