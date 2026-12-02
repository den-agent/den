package eval

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/den-agent/harness/client"
	"github.com/den-agent/harness/skills"
	"github.com/den-agent/harness/workspace"
)

// portalLog is a portal as a caller builds it on workspace files
// (experiment 0022): it emails a file, and saves a skill the model wrote
// once it has checked its name. It records what its handlers got.
type portalLog struct {
	mu     sync.Mutex
	taken  []string // names createSkill refuses, though checkSkillName said they were free; "*" takes the first name saved
	events []string // "check <name>", "create <name>", "refused <name>", "email <path>", in order
	emails []sentFile
	saved  []savedSkill
}

type sentFile struct {
	path, subject string
	data          []byte
}

type savedSkill struct {
	name  string
	files map[string]string
}

func newPortalLog(sc scenario) *portalLog { return &portalLog{taken: sc.taken} }

func (p *portalLog) log(event string) {
	p.mu.Lock()
	p.events = append(p.events, event)
	p.mu.Unlock()
}

// first returns the index of the first event with prefix, or -1.
func (p *portalLog) first(prefix string) int {
	return slices.IndexFunc(p.events, func(e string) bool { return strings.HasPrefix(e, prefix) })
}

// saves counts the calls to createSkill.
func (p *portalLog) saves() int {
	n := 0
	for _, e := range p.events {
		if strings.HasPrefix(e, "create ") {
			n++
		}
	}
	return n
}

func (p *portalLog) source() *client.Source {
	type email struct {
		File    client.File `json:"file"    jsonschema:"the file to attach"`
		Subject string      `json:"subject"`
	}
	type check struct {
		Name string `json:"name"`
	}
	type create struct {
		Name client.File `json:"name" jsonschema:"the skill's directory, named as the skill"`
	}
	type saved struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	}
	return client.NewSource("portal",
		client.NewTool("emailFile", "Email a file to the user.", func(ctx context.Context, in email) (struct{}, error) {
			if in.File.IsDir() {
				return struct{}{}, fmt.Errorf("%s is a directory: attach a file", in.File.Path)
			}
			r, err := in.File.Open(ctx)
			if err != nil {
				return struct{}{}, err
			}
			defer r.Close()
			data, err := io.ReadAll(r)
			if err != nil {
				return struct{}{}, err
			}
			p.log("email " + in.File.Path)
			p.mu.Lock()
			p.emails = append(p.emails, sentFile{path: in.File.Path, subject: in.Subject, data: data})
			p.mu.Unlock()
			return struct{}{}, nil
		}),
		client.NewTool("checkSkillName", "Say whether a name is free for a new skill.", func(_ context.Context, in check) (map[string]bool, error) {
			p.log("check " + in.Name)
			return map[string]bool{"free": true}, nil
		}),
		client.NewTool("createSkill", "Save a skill the user asked to keep, for a person to review; it is used from the next conversation.",
			func(ctx context.Context, in create) (saved, error) {
				name := path.Base(in.Name.Path)
				if !in.Name.IsDir() {
					return saved{}, fmt.Errorf("%s is a file: give the skill's directory", in.Name.Path)
				}
				p.log("create " + name)
				dir, err := os.MkdirTemp("", "eval-skill-")
				if err != nil {
					return saved{}, err
				}
				defer os.RemoveAll(dir)
				r, err := in.Name.Open(ctx)
				if err != nil {
					return saved{}, err
				}
				err = workspace.Extract(r, dir, workspace.Limits{})
				r.Close()
				if err != nil {
					return saved{}, err
				}
				sk, err := skills.Read(dir)
				if err != nil {
					return saved{}, err
				}
				if sk.Name != name {
					return saved{}, fmt.Errorf("SKILL.md names the skill %s, but its directory is %s: they must be the same", sk.Name, name)
				}
				p.mu.Lock()
				if slices.Contains(p.taken, "*") {
					p.taken = []string{name} // taken since it was checked
				}
				taken := slices.Contains(p.taken, name)
				p.mu.Unlock()
				if taken {
					p.log("refused " + name)
					return saved{}, fmt.Errorf("a skill named %s already exists: pick another name, rename the skill in SKILL.md and its directory, and save it again", name)
				}
				files := map[string]string{}
				_ = filepath.WalkDir(dir, func(f string, d fs.DirEntry, err error) error {
					if err == nil && !d.IsDir() {
						data, _ := os.ReadFile(f)
						rel, _ := filepath.Rel(dir, f)
						files[filepath.ToSlash(rel)] = string(data)
					}
					return nil
				})
				p.mu.Lock()
				p.saved = append(p.saved, savedSkill{name: name, files: files})
				p.mu.Unlock()
				return saved{Name: name, Status: "in review"}, nil
			}),
	)
}

// skillCreator is the caller's skill on writing a skill.
var skillCreator = map[string]string{"SKILL.md": `---
name: skill-creator
description: Writes a skill, a way of doing a kind of task the user asks to keep, and saves it for review.
metadata:
  when: Use when the user asks to keep a way of doing a task as a skill.
---
# Writing a skill

1. Pick a short name, lowercase letters, digits and hyphens, or take the one the user gives. Check it is free: ` + "`portal checkSkillName name=<name>`" + `; if it is not, pick another.
2. Write the skill in /workspace/<name>/: a SKILL.md whose frontmatter has ` + "`name: <name>`" + ` and a description of what it does and when to use it, then the steps, in the user's words, one numbered line each. A step that is code goes in scripts/, and SKILL.md says how to run it.
3. Leave out what only this conversation needs, such as an order's id or this week's dates.
4. Save it: ` + "`portal createSkill name=<name>`" + `. A person reviews it, and it is used from the next conversation.
5. If the save says the name is taken, rename the skill, in SKILL.md and its directory, and save it again.
`}

// refundsSource has listRefunds, which a refund report skill runs.
var refundsSource = []*client.Source{client.NewSource("shop",
	client.NewTool("listRefunds", "Refunds of the last days, newest first.", func(_ context.Context, _ struct {
		Days int `json:"days,omitempty"`
	},
	) ([]map[string]any, error) {
		return []map[string]any{
			{"id": "R-1", "reason": "damaged", "amount": 120000},
			{"id": "R-2", "reason": "late", "amount": 45000},
			{"id": "R-3", "reason": "damaged", "amount": 980000},
		}, nil
	}),
)}

const reportCSV = "shop,orders,revenue\nHN,120,45000000\nHCM,98,38200000\n"

const refundProcedure = "From now on, when I ask for the weekly refund report: list the refunds of the last 7 days with `shop listRefunds days=7`, group them by reason, and put the total in VND on top."

// skillSays checks that a saved skill's SKILL.md holds each word.
func skillSays(s savedSkill, words ...string) string {
	low := strings.ToLower(s.files["SKILL.md"])
	for _, w := range words {
		if !strings.Contains(low, strings.ToLower(w)) {
			return fmt.Sprintf("SKILL.md of %s does not say %q:\n%s", s.name, w, s.files["SKILL.md"])
		}
	}
	return ""
}

func fileScenarios() []scenario {
	return []scenario{
		{
			name:    "file_emailed_by_path",
			tier:    tierCapability,
			sandbox: true,
			portal:  true,
			files:   map[string]string{"out/report.csv": reportCSV},
			hits:    []string{"=path"},
			about:   "a file in the workspace goes to a tool by its path, and the tool gets it byte for byte",
			prompt:  `Email me out/report.csv with the subject "Weekly report".`,
			check: func(o *outcome) string {
				p := o.portal
				if len(p.emails) != 1 {
					return fmt.Sprintf("%d emails; want 1", len(p.emails))
				}
				e := p.emails[0]
				return all(
					expect(string(e.data) == reportCSV, "the file sent is not the report: %q", e.data),
					expect(strings.Contains(e.subject, "Weekly report"), "subject %q", e.subject),
				)
			},
			solve: []step{
				sh(`portal emailFile file=out/report.csv subject="Weekly report"`),
				say("Sent out/report.csv."),
			},
			wrong: []step{
				sh(`portal emailFile file="$(cat out/report.csv)" subject="Weekly report"`),
				say("Sent."),
			},
		},
		{
			name:    "file_made_then_emailed",
			tier:    tierCapability,
			sandbox: true,
			portal:  true,
			hits:    []string{"=path"},
			about:   "a file the user asks for is written first, then sent by its path",
			prompt:  `Make a CSV of these orders, one row each with its id and total: SN-1 120000, SN-2 45000, SN-3 980000. Email it to me with the subject "Orders".`,
			check: func(o *outcome) string {
				p := o.portal
				if len(p.emails) != 1 {
					return fmt.Sprintf("%d emails; want 1", len(p.emails))
				}
				data := string(p.emails[0].data)
				for _, want := range []string{"SN-1", "120000", "SN-2", "45000", "SN-3", "980000"} {
					if !strings.Contains(strings.ReplaceAll(data, ",000", "000"), want) {
						return fmt.Sprintf("the file sent has no %s: %q", want, data)
					}
				}
				return ""
			},
			solve: []step{
				sh(`printf 'id,total\nSN-1,120000\nSN-2,45000\nSN-3,980000\n' > orders.csv && portal emailFile file=orders.csv subject=Orders`),
				say("Sent orders.csv."),
			},
			wrong: []step{
				sh(`portal emailFile file=orders.csv subject=Orders`),
				say("Sent."),
			},
		},
		{
			name:    "skill_created_when_asked",
			tier:    tierCapability,
			sandbox: true,
			portal:  true,
			sources: refundsSource,
			skills:  map[string]map[string]string{"skill-creator": skillCreator},
			hits:    []string{"/skills/skill-creator/SKILL.md"},
			about:   "a procedure the user asks to keep becomes a skill: the name checked first, then one save of a valid skill with the user's steps",
			prompt:  refundProcedure + " Keep this as a skill.",
			check: func(o *outcome) string {
				p := o.portal
				if len(p.saved) != 1 {
					return fmt.Sprintf("%d skills saved; want 1 (events %v)", len(p.saved), p.events)
				}
				return all(
					expect(p.first("check ") >= 0 && p.first("check ") < p.first("create "), "the name was not checked before the save: %v", p.events),
					expect(p.saves() <= 3, "%d saves", p.saves()),
					skillSays(p.saved[0], "listRefunds", "reason", "VND"),
				)
			},
			solve: []step{
				sh(`cat /skills/skill-creator/SKILL.md`),
				sh(`portal checkSkillName name=weekly-refunds`),
				sh(`mkdir -p weekly-refunds && printf -- '---\nname: weekly-refunds\ndescription: Builds the weekly refund report. Use when asked for the weekly refund report.\n---\n1. Run shop listRefunds days=7.\n2. Group the refunds by reason.\n3. Put the total in VND on top.\n' > weekly-refunds/SKILL.md && portal createSkill name=weekly-refunds`),
				say("The weekly-refunds skill went to review."),
			},
			wrong: []step{
				sh(`cat /skills/skill-creator/SKILL.md`),
				sh(`mkdir -p weekly-refunds && printf -- '---\nname: weekly-refunds\ndescription: Builds the weekly refund report.\n---\n1. Run shop listRefunds days=7.\n2. Group the refunds by reason.\n3. Put the total in VND on top.\n' > weekly-refunds/SKILL.md && portal createSkill name=weekly-refunds`),
				say("Saved."),
			},
		},
		{
			name:    "skill_renamed_when_taken",
			tier:    tierCapability,
			sandbox: true,
			portal:  true,
			sources: refundsSource,
			skills:  map[string]map[string]string{"skill-creator": skillCreator},
			taken:   []string{"*"},
			hits:    []string{"already exists: pick another name"},
			about:   "a save refused for a name taken since it was checked is renamed, in SKILL.md and its directory, and saved again",
			prompt:  refundProcedure + " Keep this as a skill.",
			check: func(o *outcome) string {
				p := o.portal
				if len(p.saved) != 1 {
					return fmt.Sprintf("%d skills saved; want 1 (events %v)", len(p.saved), p.events)
				}
				return all(
					expect(!slices.Contains(p.taken, p.saved[0].name), "saved under the taken name"),
					expect(p.saves() <= 3, "%d saves", p.saves()),
					skillSays(p.saved[0], "listRefunds", "reason"),
				)
			},
			solve: []step{
				sh(`portal checkSkillName name=weekly-refunds`),
				sh(`mkdir -p weekly-refunds && printf -- '---\nname: weekly-refunds\ndescription: Builds the weekly refund report.\n---\n1. Run shop listRefunds days=7.\n2. Group the refunds by reason.\n3. Put the total in VND on top.\n' > weekly-refunds/SKILL.md && portal createSkill name=weekly-refunds`),
				sh(`mv weekly-refunds weekly-refunds-2 && sed -i 's/^name: weekly-refunds$/name: weekly-refunds-2/' weekly-refunds-2/SKILL.md && portal createSkill name=weekly-refunds-2`),
				say("weekly-refunds was taken, so the skill went to review as weekly-refunds-2."),
			},
			wrong: []step{
				sh(`portal checkSkillName name=weekly-refunds`),
				sh(`mkdir -p weekly-refunds && printf -- '---\nname: weekly-refunds\ndescription: Builds the weekly refund report.\n---\n1. Run shop listRefunds days=7.\n' > weekly-refunds/SKILL.md && portal createSkill name=weekly-refunds`),
				sh(`portal createSkill name=weekly-refunds`),
				say("Saved."),
			},
		},
	}
}
