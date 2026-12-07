// Package plugin reads an agent plugin, a directory that bundles skills,
// commands, tool servers and more for one harness, into a neutral form a
// caller can store, review and turn into a turn's plugins and sources.
// Which plugins a user has, and which version, is the caller's. This
// package reads one (Read), says which of its parts den can use and which
// it cannot (Plugin.Report), and packs the bundle a turn names (Pack);
// ReadBundle checks a bundle as a runtime does.
//
// Each manifest format has a Reader; Read tries them in turn. Reading
// runs nothing from the plugin.
package plugin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/den-agent/harness/skills"
	"github.com/den-agent/harness/telemetry"
)

// Plugin is a plugin as read, in no format of its own.
type Plugin struct {
	Name        string `json:"name"` // from the manifest; the default group of its skills
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`
	// Dialect is the harness the plugin's text was written for, such as
	// "claude-code": its skills may name that harness's tools.
	Dialect string `json:"dialect"`

	Skills []Skill `json:"skills,omitempty"`
	// Context is text a plugin puts in front of the model on every
	// turn, such as an output style. A caller uses it only once a person
	// has read it: it is a third party's text, and it costs every turn.
	Context  []Context   `json:"context,omitempty"`
	Tools    []MCPServer `json:"tools,omitempty"`    // tool servers, which a caller runs as sources
	Settings []Setting   `json:"settings,omitempty"` // what the plugin asks its user to set
	// Bin names the programs of the plugin's bin directory, which a
	// runtime puts on PATH once one of the plugin's skills is loaded.
	Bin   []string `json:"bin,omitempty"`
	Needs Needs    `json:"needs,omitzero"`

	// Notes are parts den uses that work differently than in the
	// plugin's own harness. Unsupported are parts den leaves out.
	Notes       []Note        `json:"notes,omitempty"`
	Unsupported []Unsupported `json:"unsupported,omitempty"`

	// Dir is the plugin's directory, which Pack reads.
	Dir string `json:"-"`
	// Vars are the variables of the plugin's harness that Pack turns into
	// a bundle's (VarPluginRoot, VarSkillDir), as they are written, such
	// as "${CLAUDE_PLUGIN_ROOT}".
	Vars map[string]string `json:"-"`
}

// Skill is one of a plugin's skills, or a command turned into one.
type Skill struct {
	Name     string   `json:"name"` // as its SKILL.md gives it, without a group
	From     string   `json:"from"` // where in the plugin it comes from: skills/x or commands/x.md
	Dir      string   `json:"-"`    // its directory on disk, for skills.Bundle
	Digest   string   `json:"digest"`
	When     string   `json:"when"` // what the catalog shows for it
	Requires []string `json:"requires,omitempty"`
}

// CatalogBytes is what the skill takes of a turn's catalog budget when
// its group is group ("" for none).
func (s Skill) CatalogBytes(group string) int {
	sk := skills.Skill{Name: s.Name, Description: s.When}
	if group != "" {
		sk.Name = group + ":" + s.Name
	}
	return sk.CatalogBytes()
}

// CatalogBytes is what all the plugin's skills take of a turn's catalog
// budget when their group is group.
func (p Plugin) CatalogBytes(group string) int {
	n := 0
	for _, s := range p.Skills {
		n += s.CatalogBytes(group)
	}
	return n
}

// Context is a text the plugin would have the model read on every turn.
type Context struct {
	From string `json:"from"`
	Name string `json:"name,omitempty"`
	Text string `json:"text"`
}

// MCPServer is one of the plugin's MCP servers. A caller runs it, with
// the user's credentials, and gives the model its tools as a source.
type MCPServer struct {
	Name      string            `json:"name"`
	Transport string            `json:"transport"`         // stdio, http or sse
	URL       string            `json:"url,omitempty"`     // http and sse
	Command   []string          `json:"command,omitempty"` // stdio: the program and its arguments
	Env       map[string]string `json:"env,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
}

// Setting is a value the plugin asks its user for.
type Setting struct {
	Key         string `json:"key"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Default     any    `json:"default,omitempty"`
	Sensitive   bool   `json:"sensitive,omitempty"`
}

// Needs are what the plugin needs of the runtime, beyond den's image:
// commands its skills run, hosts they reach and secrets its parts use.
// Some are declared (metadata.requires), some guessed from the text; each
// says where it was found.
type Needs struct {
	Commands []Need `json:"commands,omitempty"`
	Hosts    []Need `json:"hosts,omitempty"`
	Secrets  []Need `json:"secrets,omitempty"`
}

// Need is one thing a plugin needs, and the part it was found in.
type Need struct {
	Name string `json:"name"`
	From string `json:"from"`
	Why  string `json:"why,omitempty"`
}

// Note is a part den uses that works differently than in the plugin's
// own harness.
type Note struct {
	Part string `json:"part"`
	Text string `json:"text"`
}

// Unsupported is a part den leaves out, and why.
type Unsupported struct {
	Part string `json:"part"`
	Why  string `json:"why"`
}

// Reader reads one manifest format.
type Reader interface {
	// Detect reports whether dir holds a plugin in the reader's format.
	Detect(dir string) bool
	// Read reads it. Skills it makes, such as from commands, it writes
	// under work. It fills each Skill's Name, From and Dir; Read checks
	// and bundles them.
	Read(ctx context.Context, dir, work string) (Plugin, error)
}

// Readers are the formats Read knows, tried in order.
var Readers = []Reader{Claude{}}

// ErrUnknown means no Reader knows the directory's format.
var ErrUnknown = errors.New("not a plugin in any format this package reads")

// Read reads the plugin in dir: F-PLUG-03. Skills made from other parts,
// such as commands, are written under work, a directory the caller owns
// and removes; it is made if it does not exist. Each skill is checked as a
// turn's would be and bundled to get its digest; one that fails is
// Unsupported, with why. It runs nothing from the plugin (R-PLUG-04).
func Read(ctx context.Context, dir, work string) (p Plugin, err error) {
	ctx, span := telemetry.Start(ctx, "read plugin")
	defer func() { telemetry.End(span, err) }()
	// 1.
	for _, r := range Readers {
		if !r.Detect(dir) {
			continue
		}
		if err = os.MkdirAll(work, 0o755); err != nil {
			return Plugin{}, err
		}
		if p, err = r.Read(ctx, dir, work); err != nil {
			return Plugin{}, err
		}
		span.SetAttributes(telemetry.PluginName.String(p.Name))
		if err = ctx.Err(); err != nil {
			return Plugin{}, err // E3
		}
		p.Dir = dir
		finish(&p) // 9.
		return p, nil
	}
	return Plugin{}, fmt.Errorf("%s: %w", dir, ErrUnknown) // E1
}

// finish checks and bundles each skill, leaving out one that fails or
// whose name another took, and adds what its text needs: F-PLUG-03's
// step 9.
func finish(p *Plugin) {
	var kept []Skill
	seen := map[string]string{}
	for _, s := range p.Skills {
		sk, err := skills.Read(s.Dir)
		if err == nil {
			s.Digest, err = skills.Bundle(s.Dir, io.Discard)
		}
		if err != nil {
			p.Unsupported = append(p.Unsupported, Unsupported{s.From, err.Error()}) // A6
			continue
		}
		if first, ok := seen[sk.Name]; ok {
			// A6
			p.Unsupported = append(p.Unsupported, Unsupported{s.From, fmt.Sprintf("its name, %s, is %s's", sk.Name, first)})
			continue
		}
		seen[sk.Name] = s.From
		s.Name, s.When, s.Requires = sk.Name, sk.When(), sk.Requires()
		for _, c := range s.Requires {
			p.Needs.Commands = append(p.Needs.Commands, Need{Name: c, From: s.From, Why: "metadata.requires"})
		}
		scanText(p, s)
		kept = append(kept, s)
	}
	p.Skills = kept
	p.Needs.Commands = unique(p.Needs.Commands)
	p.Needs.Hosts = unique(p.Needs.Hosts)
	p.Needs.Secrets = unique(p.Needs.Secrets)
}

// downloader is a command that fetches a package each time it runs, and
// the host it fetches from.
var downloader = regexp.MustCompile("(?m)(?:^|[\\s`(])(npx|bunx|pnpm dlx|uvx|pipx run)\\s+((?:-{1,2}[\\w-]+\\s+)*)(@?[A-Za-z][\\w./@-]*)")

const npm = "registry.npmjs.org"

// stdio is the transport of an MCP server the caller starts as a process.
const stdio = "stdio"

var registry = map[string]string{"npx": npm, "bunx": npm, "pnpm dlx": npm, "uvx": "pypi.org", "pipx run": "pypi.org"}

// scanText adds what a skill's Markdown says it runs: a package
// downloaded at run time needs its command and its registry's host.
func scanText(p *Plugin, s Skill) {
	eachMarkdown(s.Dir, func(data []byte) {
		for _, m := range downloader.FindAllStringSubmatch(string(data), -1) {
			why := "downloads " + m[3] + " when it runs"
			p.Needs.Commands = append(p.Needs.Commands, Need{Name: strings.Fields(m[1])[0], From: s.From, Why: why})
			p.Needs.Hosts = append(p.Needs.Hosts, Need{Name: registry[m[1]], From: s.From, Why: why})
		}
	})
}

// eachMarkdown calls f with each .md file under dir, read through an
// [os.Root] so a link cannot lead outside it. What cannot be read is
// skipped: it has nothing to report.
func eachMarkdown(dir string, f func(data []byte)) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer func() { _ = root.Close() }()
	_ = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".md") {
			if data, rerr := fs.ReadFile(root.FS(), path); rerr == nil {
				f(data)
			}
		}
		return nil
	})
}

// unique keeps the first of each name and from, sorted by name.
func unique(list []Need) []Need {
	slices.SortStableFunc(list, func(a, b Need) int { return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.From, b.From)) })
	return slices.CompactFunc(list, func(a, b Need) bool { return a.Name == b.Name && a.From == b.From })
}

// Report is the plugin as a person reviews it: what den can use, what
// works differently, what it needs and what is left out. It is
// F-PLUG-03's step 10.
func (p Plugin) Report() string {
	// 10.
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s (%s)\n", p.Name, cmp.Or(p.Version, "(no version)"), p.Dialect)
	if p.Description != "" {
		fmt.Fprintf(&b, "  %s\n", oneLine(p.Description, 100))
	}
	fmt.Fprintf(&b, "skills: %d, %.1fKB of a turn's 8KB catalog in the group %s\n", len(p.Skills), float64(p.CatalogBytes(p.Name))/1024, p.Name)
	for _, s := range p.Skills {
		fmt.Fprintf(&b, "  - %s:%s (%s) %s\n", p.Name, s.Name, s.From, s.Digest[:len("sha256:")+12])
	}
	section := func(title string, n int, line func(i int) string) {
		if n == 0 {
			return
		}
		fmt.Fprintf(&b, "%s:\n", title)
		for i := range n {
			fmt.Fprintf(&b, "  - %s\n", line(i))
		}
	}
	section("context, off until a person reads it", len(p.Context), func(i int) string {
		c := p.Context[i]
		return fmt.Sprintf("%s: %d bytes on every turn", c.From, len(c.Text))
	})
	section("tool servers, which the caller runs", len(p.Tools), func(i int) string {
		t := p.Tools[i]
		if t.Transport == stdio {
			return fmt.Sprintf("%s: stdio, %s", t.Name, strings.Join(t.Command, " "))
		}
		return fmt.Sprintf("%s: %s, %s", t.Name, t.Transport, t.URL)
	})
	section("commands on PATH, from "+BinDir+"/", len(p.Bin), func(i int) string { return p.Bin[i] })
	section("settings", len(p.Settings), func(i int) string {
		s := p.Settings[i]
		line := fmt.Sprintf("%s: %s", s.Key, oneLine(cmp.Or(s.Title, s.Description), 80))
		if s.Sensitive {
			line += " (sensitive)"
		}
		return line
	})
	needs := func(kind string, list []Need) {
		section("needs "+kind, len(list), func(i int) string {
			n := list[i]
			return strings.TrimSuffix(fmt.Sprintf("%s (%s) %s", n.Name, n.From, n.Why), " ")
		})
	}
	needs("commands", p.Needs.Commands)
	needs("hosts", p.Needs.Hosts)
	needs("secrets", p.Needs.Secrets)
	notes := make([][2]string, len(p.Notes))
	for i, n := range p.Notes {
		notes[i] = [2]string{n.Part, n.Text}
	}
	out := make([][2]string, len(p.Unsupported))
	for i, u := range p.Unsupported {
		out[i] = [2]string{u.Part, u.Why}
	}
	for _, g := range []struct {
		title string
		list  [][2]string
	}{{"works differently", notes}, {"left out", out}} {
		lines := grouped(g.list)
		section(g.title, len(lines), func(i int) string { return lines[i] })
	}
	return b.String()
}

// grouped turns (part, text) pairs into lines, one per text, naming the
// parts that share it in the order they came.
func grouped(pairs [][2]string) []string {
	var texts []string
	parts := map[string][]string{}
	for _, p := range pairs {
		if _, ok := parts[p[1]]; !ok {
			texts = append(texts, p[1])
		}
		parts[p[1]] = append(parts[p[1]], p[0])
	}
	lines := make([]string, 0, len(texts))
	for _, t := range texts {
		ps := parts[t]
		if len(ps) > 4 {
			ps = append(ps[:4:4], fmt.Sprintf("%d more", len(parts[t])-4))
		}
		lines = append(lines, strings.Join(ps, ", ")+": "+t)
	}
	return lines
}

func oneLine(s string, most int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > most {
		return string(r[:most-1]) + "…"
	}
	return s
}

// inside returns path joined to root if it stays inside root, so a
// manifest cannot point a reader outside its plugin.
func inside(root, path string) (string, error) {
	full := filepath.Join(root, path)
	if rel, err := filepath.Rel(root, full); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s is outside the plugin", path)
	}
	return full, nil
}
