package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// Claude reads Claude Code plugins: a directory with an optional
// .claude-plugin/plugin.json, and skills/, commands/, agents/,
// hooks/hooks.json, .mcp.json, .lsp.json and output-styles/ in their
// default places or where the manifest says
// (https://code.claude.com/docs/en/plugins/manifest-reference).
type Claude struct{}

// claudeManifest is plugin.json. The component fields take a path, a
// list of them or an inline value, so they are read as they come.
type claudeManifest struct {
	Name         string                     `json:"name"`
	Version      string                     `json:"version"`
	Description  string                     `json:"description"`
	Skills       json.RawMessage            `json:"skills"`
	Commands     json.RawMessage            `json:"commands"`
	Agents       json.RawMessage            `json:"agents"`
	Hooks        json.RawMessage            `json:"hooks"`
	MCPServers   json.RawMessage            `json:"mcpServers"`
	LSPServers   json.RawMessage            `json:"lspServers"`
	OutputStyles json.RawMessage            `json:"outputStyles"`
	UserConfig   map[string]claudeSetting   `json:"userConfig"`
	Network      claudeNetwork              `json:"network"`
	Dependencies []json.RawMessage          `json:"dependencies"`
	Experimental map[string]json.RawMessage `json:"experimental"`
	Workflows    json.RawMessage            `json:"workflows"`
	Channels     json.RawMessage            `json:"channels"`
	Themes       json.RawMessage            `json:"themes"`
	Monitors     json.RawMessage            `json:"monitors"`
}

type claudeNetwork struct {
	Hosts []string `json:"hosts"`
}

type claudeSetting struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Default     any    `json:"default"`
	Sensitive   bool   `json:"sensitive"`
}

const (
	claudeManifestPath = ".claude-plugin/plugin.json"
	skillFile          = "SKILL.md"
	strTag             = "!!str"
)

// Detect reports whether dir has a Claude Code manifest, or, without one,
// the parts of a plugin in their default places (F-PLUG-03's step 1).
func (Claude) Detect(dir string) bool {
	for _, p := range []string{claudeManifestPath, "skills", "commands", ".mcp.json", skillFile} {
		if _, err := os.Stat(filepath.Join(dir, p)); err == nil {
			return true
		}
	}
	return false
}

// Read reads the plugin in dir: F-PLUG-03's steps 2 to 8.
func (Claude) Read(_ context.Context, dir, work string) (Plugin, error) {
	// 2.
	var m claudeManifest
	data, err := os.ReadFile(filepath.Join(dir, claudeManifestPath))
	switch {
	case err == nil:
		if jerr := json.Unmarshal(data, &m); jerr != nil {
			err = jerr
			return Plugin{}, fmt.Errorf("%s: %w", claudeManifestPath, err) // E2
		}
	case errors.Is(err, fs.ErrNotExist):
	default:
		return Plugin{}, err
	}
	if m.Name == "" {
		m.Name = filepath.Base(dir) // A1
	}
	r := &claudeRead{dir: dir, work: work, m: m, p: Plugin{Name: m.Name, Version: m.Version, Description: m.Description, Dialect: "claude-code", Vars: claudeVars}}
	steps := []func() error{r.skills, r.commands, r.agents, r.hooks, r.mcp, r.lsp, r.outputStyles, r.rest}
	for _, step := range steps {
		if err := step(); err != nil {
			return Plugin{}, err
		}
	}
	for _, s := range r.p.Skills {
		r.scan(s) // 8.
	}
	return r.p, nil
}

type claudeRead struct {
	dir, work string
	m         claudeManifest
	p         Plugin
}

func (r *claudeRead) leaveOut(part, why string) {
	r.p.Unsupported = append(r.p.Unsupported, Unsupported{part, why})
}

func (r *claudeRead) note(part, text string) { r.p.Notes = append(r.p.Notes, Note{part, text}) }

// rel is path relative to the plugin's directory, as the report names it.
func (r *claudeRead) rel(path string) string {
	if rel, err := filepath.Rel(r.dir, path); err == nil {
		return filepath.ToSlash(rel)
	}
	return path
}

// path resolves a path the manifest gives for part: inside the plugin,
// and there. It leaves the part out and returns "" if not (F-PLUG-03 A3).
func (r *claudeRead) path(part, p string) string {
	full, err := inside(r.dir, p)
	if err == nil {
		_, err = os.Stat(full)
	}
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = errors.New("it does not exist")
		}
		r.leaveOut(part+" "+p, err.Error()) // F-PLUG-03 A3
		return ""
	}
	return full
}

// paths reads a component field that is a path or a list of them.
func paths(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}, nil
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return nil, errors.New("want a path or a list of paths")
	}
	return many, nil
}

// skills finds skills/<name>/SKILL.md, the manifest's skill paths (which
// add to skills/), and a SKILL.md at the root of a plugin with neither:
// F-PLUG-03's step 3.
func (r *claudeRead) skills() error {
	// 3.
	var dirs []string
	entries, _ := os.ReadDir(filepath.Join(r.dir, "skills"))
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, filepath.Join(r.dir, "skills", e.Name()))
		}
	}
	listed, err := paths(r.m.Skills)
	if err != nil {
		return fmt.Errorf("%s: skills: %w", claudeManifestPath, err) // E2
	}
	for _, p := range listed {
		full := r.path("skills", p)
		if full == "" {
			continue
		}
		if isFile(filepath.Join(full, skillFile)) {
			dirs = append(dirs, full)
			continue
		}
		sub, _ := os.ReadDir(full)
		for _, e := range sub {
			if e.IsDir() {
				dirs = append(dirs, filepath.Join(full, e.Name()))
			}
		}
	}
	if len(dirs) == 0 && len(listed) == 0 && isFile(filepath.Join(r.dir, skillFile)) {
		dirs = append(dirs, r.dir)
	}
	slices.Sort(dirs)
	for _, d := range slices.Compact(dirs) {
		if !isFile(filepath.Join(d, skillFile)) {
			continue
		}
		if err := r.skill(d); err != nil {
			return err
		}
	}
	return nil
}

// skill adds the skill in dir. A SKILL.md that den would refuse but
// Claude Code reads (see fixFront) is fixed in a copy under work, with a
// note: F-PLUG-03 A2.
func (r *claudeRead) skill(dir string) error {
	from := r.rel(dir)
	if from == "." {
		from = skillFile
	}
	data, err := os.ReadFile(filepath.Join(dir, skillFile))
	if err != nil {
		return err
	}
	front, body, err := splitFront(data)
	switch {
	case errors.Is(err, errNoFront):
		front = nil // Claude Code reads it, as it reads a command
	case err != nil:
		r.leaveOut(from, "SKILL.md: "+err.Error()) // A3
		return nil                                 //nolint:nilerr // the plugin's problem, reported as left out
	default:
	}
	name := skillName(filepath.Base(dir))
	if from == skillFile {
		name = skillName(r.m.Name)
	}
	fixed, changes, err := fixFront(front, body, name)
	if err != nil {
		r.leaveOut(from, "SKILL.md frontmatter: "+err.Error()) // A3
		return nil                                             //nolint:nilerr // the plugin's problem, reported as left out
	}
	r.ignored(from, front)
	if len(changes) == 0 {
		r.p.Skills = append(r.p.Skills, Skill{From: from, Dir: dir})
		return nil
	}
	// A2
	copyDir := filepath.Join(r.work, "skills", strings.ReplaceAll(from, "/", "_"))
	if err := os.CopyFS(copyDir, os.DirFS(dir)); err != nil {
		r.leaveOut(from, "copying it to fix its SKILL.md: "+err.Error())
		return nil //nolint:nilerr // the plugin's problem, reported as left out
	}
	if err := os.WriteFile(filepath.Join(copyDir, skillFile), joinFront(fixed, body), 0o644); err != nil {
		return err
	}
	r.note(from, "den's copy "+strings.Join(changes, ", ")+", so its digest is not the published bundle's")
	r.p.Skills = append(r.p.Skills, Skill{From: from, Dir: copyDir})
	return nil
}

// claudeOnly are SKILL.md and command fields den does not act on, and
// what each does in Claude Code.
var claudeOnly = map[string]string{
	"allowed-tools":            "tools it may use without asking",
	"disallowed-tools":         "tools it may not use",
	"model":                    "the model it runs on",
	"effort":                   "the effort it runs at",
	"context":                  "running it in a subagent",
	"agent":                    "the subagent it runs in",
	"hooks":                    "hooks while it runs",
	"paths":                    "the files that bring it up",
	"shell":                    "the shell of its !`command` lines",
	"disable-model-invocation": "keeping it out of the model's choice; den lists every skill in the catalog",
	"user-invocable":           "whether a user can type it as a command",
	"background":               "running it in the background",
}

// ignored notes the Claude Code fields of a SKILL.md that den does not act on.
func (r *claudeRead) ignored(from string, front []byte) {
	var fields map[string]any
	_ = yaml.Unmarshal(front, &fields)
	var keys []string
	for k := range fields {
		if _, ok := claudeOnly[k]; ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		r.note(from, k+" is ignored: in Claude Code it sets "+claudeOnly[k])
	}
}

// commands turns each command into a skill under work: commands/*.md and
// its subdirectories, or what the manifest lists instead. It is
// F-PLUG-03's step 4.
func (r *claudeRead) commands() error {
	// 4.
	type cmd struct{ name, from, content string }
	var cmds []cmd
	addFile := func(path, base string) error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(base, path)
		name := strings.ReplaceAll(strings.TrimSuffix(filepath.ToSlash(rel), ".md"), "/", ":")
		cmds = append(cmds, cmd{name, r.rel(path), string(data)})
		return nil
	}
	walk := func(root string) error {
		return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".md") {
				return err
			}
			return addFile(path, root)
		})
	}
	switch raw := r.m.Commands; {
	case len(raw) == 0:
		if isDir(filepath.Join(r.dir, "commands")) {
			if err := walk(filepath.Join(r.dir, "commands")); err != nil {
				return err
			}
		}
	case bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")):
		var inline map[string]struct {
			Source      string `json:"source"`
			Content     string `json:"content"`
			Description string `json:"description"`
		}
		if err := json.Unmarshal(raw, &inline); err != nil {
			return fmt.Errorf("%s: commands: %w", claudeManifestPath, err) // E2
		}
		for _, name := range sortedKeys(inline) {
			c := inline[name]
			if c.Source != "" {
				full := r.path("commands."+name, c.Source)
				if full == "" {
					continue
				}
				data, err := os.ReadFile(full)
				if err != nil {
					return err
				}
				c.Content = string(data)
			}
			if c.Description != "" && !strings.HasPrefix(c.Content, "---\n") {
				c.Content = "---\ndescription: " + quote(c.Description) + "\n---\n" + c.Content
			}
			cmds = append(cmds, cmd{name, claudeManifestPath + " commands." + name, c.Content})
		}
	default:
		list, err := paths(raw)
		if err != nil {
			return fmt.Errorf("%s: commands: %w", claudeManifestPath, err) // E2
		}
		for _, p := range list {
			full := r.path("commands", p)
			if full == "" {
				continue
			}
			var err error
			if isDir(full) {
				err = walk(full)
			} else {
				err = addFile(full, filepath.Dir(full))
			}
			if err != nil {
				return err
			}
		}
	}
	for _, c := range cmds {
		if err := r.command(c.name, c.from, []byte(c.content)); err != nil {
			return err
		}
	}
	return nil
}

var (
	argsRef  = regexp.MustCompile(`\$ARGUMENTS|\$\d\b`)
	shellRun = regexp.MustCompile("!`[^`]+`")
)

// command writes a command as a skill under work, F-PLUG-03's step 4. Its
// name is the command's, as skillName makes it: "db:migrate" (for a
// subdirectory) is db-migrate.
func (r *claudeRead) command(name, from string, data []byte) error {
	skill := skillName(name)
	front, body, err := splitFront(data)
	if err != nil {
		front, body = nil, data // a command needs no frontmatter
	}
	fixed, changes, err := fixFront(front, body, skill)
	if err != nil {
		r.leaveOut(from, "frontmatter: "+err.Error()) // A3
		return nil                                    //nolint:nilerr // the plugin's problem, reported as left out
	}
	// A4
	if slices.ContainsFunc(changes, func(c string) bool { return strings.HasPrefix(c, "rewrites") }) {
		r.note(from, "its frontmatter is not valid YAML; each key: value line is read as a string")
	}
	r.ignored(from, front)
	dir := filepath.Join(r.work, "commands", skill)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, skillFile), joinFront(fixed, body), 0o644); err != nil {
		return err
	}
	if skill != name {
		r.note(from, "the command "+name+" is the skill "+skill)
	}
	if argsRef.Match(body) {
		r.note(from, "$ARGUMENTS and $1… are not filled in: the user's words follow the chosen skill in the message")
	}
	if shellRun.Match(body) {
		r.note(from, "a !`command` line is not run before the model reads it; the model reads the line")
	}
	r.p.Skills = append(r.p.Skills, Skill{From: from, Dir: dir})
	return nil
}

// agents leaves out each subagent (F-PLUG-03 A5).
func (r *claudeRead) agents() error {
	var files []string
	if list, err := paths(r.m.Agents); err != nil {
		return fmt.Errorf("%s: agents: %w", claudeManifestPath, err) // E2
	} else if list != nil {
		files = list
	} else {
		_ = filepath.WalkDir(filepath.Join(r.dir, "agents"), func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(path, ".md") {
				files = append(files, r.rel(path))
			}
			return nil
		})
	}
	for _, f := range files {
		r.leaveOut(strings.TrimPrefix(f, "./"), "a subagent: den has none") // A5
	}
	return nil
}

// hooks leaves out each hook event, from hooks/hooks.json and the
// manifest's hooks (F-PLUG-03 A5).
func (r *claudeRead) hooks() error {
	events := map[string]bool{}
	read := func(data []byte, wrapped bool) error {
		var v struct {
			Hooks map[string]json.RawMessage `json:"hooks"`
		}
		if wrapped {
			if err := json.Unmarshal(data, &v); err != nil {
				return err
			}
		} else if err := json.Unmarshal(data, &v.Hooks); err != nil {
			return err
		}
		for e := range v.Hooks {
			events[e] = true
		}
		return nil
	}
	if data, err := os.ReadFile(filepath.Join(r.dir, "hooks", "hooks.json")); err == nil {
		if err := read(data, true); err != nil {
			return fmt.Errorf("hooks/hooks.json: %w", err) // E2
		}
	}
	if err := eachValue(r.m.Hooks, func(raw json.RawMessage) error {
		var path string
		if json.Unmarshal(raw, &path) != nil {
			return read(raw, false)
		}
		full := r.path("hooks", path)
		if full == "" {
			return nil
		}
		data, err := os.ReadFile(full)
		if err != nil {
			return err
		}
		return read(data, true)
	}); err != nil {
		return fmt.Errorf("%s: hooks: %w", claudeManifestPath, err)
	}
	for _, e := range sortedKeys(events) {
		why := "a hook runs on the host at an event of Claude Code's; den runs no hook"
		if e == "SessionStart" {
			why = "its output is context at the start of a session; den runs no hook: run it once where it cannot harm, read what it prints, and use that as context if it is fixed text"
		}
		r.leaveOut("hooks "+e, why) // A5
	}
	return nil
}

// eachValue calls f with raw, or with each element if raw is a list.
func eachValue(raw json.RawMessage, f func(json.RawMessage) error) error {
	if len(raw) == 0 {
		return nil
	}
	if t := bytes.TrimSpace(raw); len(t) > 0 && t[0] == '[' {
		var list []json.RawMessage
		if err := json.Unmarshal(raw, &list); err != nil {
			return err
		}
		for _, v := range list {
			if err := f(v); err != nil {
				return err
			}
		}
		return nil
	}
	return f(raw)
}

type claudeMCP struct {
	Type          string            `json:"type"`
	Command       string            `json:"command"`
	Args          []string          `json:"args"`
	Env           map[string]string `json:"env"`
	URL           string            `json:"url"`
	Headers       map[string]string `json:"headers"`
	HeadersHelper string            `json:"headersHelper"`
}

// mcp reads .mcp.json and the manifest's mcpServers, F-PLUG-03's step 5;
// a later server of a name replaces an earlier one, as in Claude Code.
func (r *claudeRead) mcp() error {
	// 5.
	servers := map[string]claudeMCP{}
	from := map[string]string{}
	read := func(data []byte, where string) error {
		var top map[string]json.RawMessage
		if err := json.Unmarshal(data, &top); err != nil {
			return err
		}
		if wrapped, ok := top["mcpServers"]; ok {
			top = nil
			if err := json.Unmarshal(wrapped, &top); err != nil {
				return err
			}
		}
		for name, raw := range top {
			var s claudeMCP
			if err := json.Unmarshal(raw, &s); err != nil {
				return fmt.Errorf("server %s: %w", name, err)
			}
			servers[name], from[name] = s, where
		}
		return nil
	}
	if data, err := os.ReadFile(filepath.Join(r.dir, ".mcp.json")); err == nil {
		if err := read(data, ".mcp.json"); err != nil {
			return fmt.Errorf(".mcp.json: %w", err) // E2
		}
	}
	if err := eachValue(r.m.MCPServers, func(raw json.RawMessage) error {
		var path string
		if json.Unmarshal(raw, &path) != nil {
			return read(raw, claudeManifestPath)
		}
		if strings.HasPrefix(path, "https://") || strings.HasSuffix(path, ".mcpb") || strings.HasSuffix(path, ".dxt") {
			r.leaveOut("mcpServers "+path, "an MCP bundle: unpack it and read its server yourself") // A5
			return nil
		}
		full := r.path("mcpServers", path)
		if full == "" {
			return nil
		}
		data, err := os.ReadFile(full)
		if err != nil {
			return err
		}
		return read(data, r.rel(full))
	}); err != nil {
		return fmt.Errorf("%s: mcpServers: %w", claudeManifestPath, err)
	}
	for _, name := range sortedKeys(servers) {
		s, part := servers[name], from[name]+" "+name
		t := MCPServer{Name: name, Transport: s.Type, URL: s.URL, Env: s.Env, Headers: s.Headers}
		switch s.Type {
		case "", stdio:
			if s.URL != "" {
				r.leaveOut(part, "a url with no type, which Claude Code refuses too") // A5
				continue
			}
			t.Transport, t.Command = stdio, append([]string{s.Command}, s.Args...)
		case "http", "streamable-http":
			t.Transport = "http"
		case "sse", "ws":
		case "sdk":
			r.leaveOut(part, "an SDK server, which lives in Claude Code's own process") // A5
			continue
		default:
			r.leaveOut(part, "transport "+s.Type+" is unknown") // A5
			continue
		}
		if s.HeadersHelper != "" {
			r.note(part, "headersHelper is not run: the caller sets the headers")
		}
		r.secrets(part, s)
		if raw, _ := json.Marshal(s); bytes.Contains(raw, []byte("${CLAUDE_PLUGIN_ROOT}")) {
			r.note(part, "uses ${CLAUDE_PLUGIN_ROOT}: the caller runs it from the plugin's files and fills it in")
		}
		r.p.Tools = append(r.p.Tools, t)
	}
	return nil
}

// envRef is a ${VAR} or ${VAR:-default} reference.
var envRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_.]*)(?::-[^}]*)?\}`)

// secrets adds the variables a server's config takes from the
// environment, other than Claude Code's own and the plugin's settings.
func (r *claudeRead) secrets(part string, s claudeMCP) {
	text := make([]string, 0, 2+len(s.Args)+len(s.Env)+len(s.Headers))
	text = append(text, s.Command, s.URL)
	text = append(text, s.Args...)
	for _, k := range sortedKeys(s.Env) {
		text = append(text, s.Env[k])
	}
	for _, k := range sortedKeys(s.Headers) {
		text = append(text, s.Headers[k])
	}
	for _, m := range envRef.FindAllStringSubmatch(strings.Join(text, "\n"), -1) {
		if v := m[1]; !strings.HasPrefix(v, "CLAUDE_") && !strings.HasPrefix(v, "user_config.") {
			r.p.Needs.Secrets = append(r.p.Needs.Secrets, Need{Name: v, From: part, Why: "taken from the environment"})
		}
	}
}

// lsp leaves out LSP servers (F-PLUG-03 A5).
func (r *claudeRead) lsp() error {
	if isFile(filepath.Join(r.dir, ".lsp.json")) {
		r.leaveOut(".lsp.json", "language servers: den runs none") // A5
	}
	if len(r.m.LSPServers) > 0 {
		r.leaveOut(claudeManifestPath+" lspServers", "language servers: den runs none")
	}
	return nil
}

// outputStyles reads each output style as context: output-styles/*.md, or
// what the manifest lists instead. It is F-PLUG-03's step 6.
func (r *claudeRead) outputStyles() error {
	// 6.
	var files []string
	list, err := paths(r.m.OutputStyles)
	if err != nil {
		return fmt.Errorf("%s: outputStyles: %w", claudeManifestPath, err) // E2
	}
	if list == nil && isDir(filepath.Join(r.dir, "output-styles")) {
		list = []string{"output-styles"}
	}
	for _, p := range list {
		full := r.path("outputStyles", p)
		if full == "" {
			continue
		}
		if isFile(full) {
			files = append(files, full)
			continue
		}
		entries, _ := os.ReadDir(full)
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
				files = append(files, filepath.Join(full, e.Name()))
			}
		}
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		front, body, err := splitFront(data)
		if err != nil {
			body = data
		}
		var v struct{ Name string }
		_ = yaml.Unmarshal(front, &v)
		name := v.Name
		if name == "" {
			name = strings.TrimSuffix(filepath.Base(f), ".md")
		}
		r.p.Context = append(r.p.Context, Context{From: r.rel(f), Name: name, Text: strings.TrimSpace(string(body))})
	}
	return nil
}

// otherManifests are files by which a plugin also serves other harnesses.
var otherManifests = []string{".codex-plugin", ".cursor-plugin", ".opencode", "gemini-extension.json", ".kimi-plugin", ".devin-plugin", ".hermes-plugin", ".muse-plugin"}

// rest reads the manifest's settings, hosts and dependencies, and leaves
// out the parts that are Claude Code's own: F-PLUG-03's step 7.
func (r *claudeRead) rest() error {
	// 7.
	for _, k := range sortedKeys(r.m.UserConfig) {
		s := r.m.UserConfig[k]
		r.p.Settings = append(r.p.Settings, Setting{Key: k, Title: s.Title, Description: s.Description, Default: s.Default, Sensitive: s.Sensitive})
	}
	for _, h := range r.m.Network.Hosts {
		r.p.Needs.Hosts = append(r.p.Needs.Hosts, Need{Name: h, From: claudeManifestPath, Why: "network.hosts"})
	}
	for _, d := range r.m.Dependencies {
		var name string
		if json.Unmarshal(d, &name) != nil {
			var v struct {
				Name string `json:"name"`
			}
			_ = json.Unmarshal(d, &v)
			name = v.Name
		}
		r.note(claudeManifestPath, "depends on the plugin "+name+": import it too")
	}
	r.readBin()
	own := map[string]json.RawMessage{"workflows": r.m.Workflows, "channels": r.m.Channels, "themes": r.m.Themes, "monitors": r.m.Monitors}
	for k, v := range r.m.Experimental {
		own["experimental."+k] = v
	}
	for _, k := range sortedKeys(own) {
		if len(own[k]) > 0 {
			r.leaveOut(claudeManifestPath+" "+k, "Claude Code's own") // A5
		}
	}
	for _, dir := range []string{"workflows", "themes", "monitors"} {
		if isDir(filepath.Join(r.dir, dir)) && len(own[dir]) == 0 {
			r.leaveOut(dir+"/", "Claude Code's own")
		}
	}
	var also []string
	for _, f := range otherManifests {
		if _, err := os.Stat(filepath.Join(r.dir, f)); err == nil {
			also = append(also, f)
		}
	}
	if len(also) > 0 { // A7
		r.note("plugin", "it also has manifests for other harnesses ("+strings.Join(also, ", ")+"); only Claude Code's is read")
	}
	return nil
}

// claudeVars are the variables Claude Code fills in within a skill, as a
// bundle names them.
var claudeVars = map[string]string{"${CLAUDE_PLUGIN_ROOT}": VarPluginRoot, "${CLAUDE_SKILL_DIR}": VarSkillDir}

var (
	// claudeTool is a Claude Code tool named as one: in backticks, or
	// before "tool".
	claudeTool = regexp.MustCompile("`(Task|Agent|TodoWrite|WebFetch|WebSearch|AskUserQuestion|NotebookEdit|Skill|Glob|Grep|Read|Write|Edit|MultiEdit|Bash|BashOutput|KillShell)`|\\b(Task|Agent|TodoWrite|WebFetch|WebSearch|AskUserQuestion|NotebookEdit|Skill|Glob|Grep|Read|Write|Edit|MultiEdit|Bash|BashOutput|KillShell) tool\\b")
	// claudeVar is a variable Claude Code fills in within a skill's text.
	claudeVar = regexp.MustCompile(`\$\{(CLAUDE_[A-Z_]+|user_config\.[A-Za-z0-9_]+)\}`)
)

// scan notes the Claude Code tools a skill's Markdown names, and the
// variables in it that Claude Code would fill in (F-PLUG-03's step 8).
func (r *claudeRead) scan(s Skill) {
	tools, vars := map[string]bool{}, map[string]bool{}
	eachMarkdown(s.Dir, func(data []byte) {
		for _, m := range claudeTool.FindAllStringSubmatch(string(data), -1) {
			tools[m[1]+m[2]] = true
		}
		for _, m := range claudeVar.FindAllStringSubmatch(string(data), -1) {
			vars["${"+m[1]+"}"] = true
		}
	})
	if len(tools) > 0 {
		r.note(s.From, "names Claude Code tools: "+strings.Join(sortedKeys(tools), ", "))
	}
	if len(vars) > 0 {
		r.note(s.From, "uses "+strings.Join(sortedKeys(vars), ", ")+", which den does not fill in")
	}
}

// errNoFront means a Markdown file does not start with frontmatter.
var errNoFront = errors.New("no --- line of YAML frontmatter at the start")

// splitFront splits a Markdown file into its YAML frontmatter and body.
// With errNoFront, body is the whole file.
func splitFront(data []byte) (front, body []byte, err error) {
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	rest, ok := bytes.CutPrefix(data, []byte("---\n"))
	if !ok {
		return nil, data, errNoFront
	}
	if front, body, ok = bytes.Cut(rest, []byte("\n---\n")); ok {
		return front, body, nil
	}
	if front, ok = bytes.CutSuffix(rest, []byte("\n---")); ok {
		return front, nil, nil
	}
	return nil, nil, errors.New("no closing --- line")
}

func joinFront(front, body []byte) []byte {
	return slices.Concat([]byte("---\n"), bytes.TrimRight(front, "\n"), []byte("\n---\n"), body)
}

// fixFront returns the frontmatter with what den needs that Claude Code
// does without: a name den takes (the directory's, made one by skillName,
// when it has none or one den refuses), a description (the body's first
// paragraph), when_to_use folded into the description, which is what the
// catalog shows, a description and compatibility cut to the spec's
// length, and metadata whose values are all strings. changes says what it
// did; none means front is fine as it is.
func fixFront(front, body []byte, name string) (fixed []byte, changes []string, err error) {
	var doc yaml.Node
	if yaml.Unmarshal(front, &doc) != nil {
		// Claude Code reads such a file too, so read it the way it is
		// usually meant: each "key: value" line a string.
		doc = lenientFront(front)
		changes = append(changes, "rewrites its frontmatter, which is not valid YAML, reading each key: value line as a string")
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	m := doc.Content[0]
	if m.Kind != yaml.MappingNode {
		return nil, nil, errors.New("not a mapping")
	}
	get := func(k string) *yaml.Node {
		for i := 0; i+1 < len(m.Content); i += 2 {
			if m.Content[i].Value == k {
				return m.Content[i+1]
			}
		}
		return nil
	}
	set := func(k, v string) {
		if n := get(k); n != nil {
			n.Kind, n.Tag, n.Value, n.Style = yaml.ScalarNode, strTag, v, 0
			return
		}
		m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: k}, &yaml.Node{Kind: yaml.ScalarNode, Tag: strTag, Value: v})
	}
	switch n := get("name"); {
	case n == nil || n.Kind == yaml.ScalarNode && strings.TrimSpace(n.Value) == "":
		set("name", name)
		changes = append(changes, "adds name: "+name)
	case n.Kind != yaml.ScalarNode || !validName(n.Value):
		was := n.Value
		set("name", name)
		changes = append(changes, fmt.Sprintf("names it %s for %q, a name den refuses", name, was))
	default:
	}
	desc := ""
	if n := get("description"); n != nil {
		desc = strings.TrimSpace(n.Value)
	}
	if desc == "" {
		desc = firstParagraph(body)
		if desc == "" {
			desc = "The " + name + " command."
		}
		set("description", desc)
		changes = append(changes, "adds a description from its first paragraph")
	}
	if n := get("when_to_use"); n != nil && strings.TrimSpace(n.Value) != "" {
		if when := get("metadata"); when == nil || !hasKey(when, "when") {
			set("description", desc+" "+strings.TrimSpace(n.Value))
			changes = append(changes, "adds when_to_use to its description")
		}
	}
	for _, f := range []struct {
		key  string
		most int
		trim bool // whether skills.Read counts it trimmed
	}{{"description", maxDescription, true}, {"compatibility", maxCompatibility, false}} {
		n := get(f.key)
		if n == nil || n.Kind != yaml.ScalarNode {
			continue
		}
		if v := n.Value; f.trim && utf8.RuneCountInString(strings.TrimSpace(v)) > f.most || !f.trim && utf8.RuneCountInString(v) > f.most {
			set(f.key, cut(n.Value, f.most))
			changes = append(changes, fmt.Sprintf("cuts its %s to %d characters", f.key, f.most))
		}
	}
	if n := get("metadata"); n != nil {
		changes = append(changes, fixMetadata(m, n)...)
	}
	if len(changes) == 0 {
		return front, nil, nil
	}
	out, err := yaml.Marshal(&doc)
	return out, changes, err
}

// The spec's limits on a skill's name, description and compatibility, as
// skills.Read checks them.
const (
	maxName          = 64
	maxDescription   = 1024
	maxCompatibility = 500
)

var nameForm = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func validName(s string) bool { return nameForm.MatchString(s) && utf8.RuneCountInString(s) <= maxName }

var notNameChars = regexp.MustCompile(`[^a-z0-9]+`)

// skillName makes s a name den takes: lowercase, each run of other
// characters a hyphen ("db:migrate" and "Bad_Name" are db-migrate and
// bad-name), at most 64 characters.
func skillName(s string) string {
	s = strings.Trim(notNameChars.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > maxName {
		s = strings.TrimRight(s[:maxName], "-")
	}
	return s
}

// cut cuts s, on one line, to at most n characters, at a space where
// there is one, ending it with "…".
func cut(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) <= n {
		return string(r)
	}
	r = r[:n-1]
	if i := strings.LastIndex(string(r), " "); i > len(string(r))/2 {
		r = []rune(string(r)[:i])
	}
	return strings.TrimRight(string(r), " ,;:.") + "…"
}

// fixMetadata makes the frontmatter's metadata what the spec says, a map
// of strings, as den reads it. A value that is a list or a map becomes its
// JSON; metadata.requires, the commands a skill runs, becomes their names
// with spaces between, from a list or from the bins of a map (as
// OpenClaw's skills give them), and is dropped if it has neither.
// Metadata that is not a map is dropped. It returns what it changed.
func fixMetadata(front, md *yaml.Node) []string {
	if md.Kind != yaml.MappingNode {
		for i := 0; i+1 < len(front.Content); i += 2 {
			if front.Content[i+1] == md {
				front.Content = slices.Delete(front.Content, i, i+2)
				break
			}
		}
		return []string{"drops its metadata, which is not a map"}
	}
	var changes, nested []string
	for i := 0; i+1 < len(md.Content); i += 2 {
		k, v := md.Content[i].Value, md.Content[i+1]
		if v.Kind == yaml.ScalarNode {
			continue
		}
		str := &yaml.Node{Kind: yaml.ScalarNode, Tag: strTag}
		if k == "requires" {
			names := commandNames(v)
			if len(names) == 0 {
				md.Content = slices.Delete(md.Content, i, i+2)
				i -= 2
				changes = append(changes, "drops metadata.requires, which names no commands")
				continue
			}
			str.Value = strings.Join(names, " ")
			md.Content[i+1] = str
			changes = append(changes, "gives metadata.requires as the names of its commands")
			continue
		}
		var x any
		_ = v.Decode(&x)
		js, err := json.Marshal(x)
		if err != nil { // a map with keys that are not strings: its YAML, on one line
			v.Style = yaml.FlowStyle
			js, _ = yaml.Marshal(v)
			js = []byte(strings.Join(strings.Fields(string(js)), " "))
		}
		str.Value = string(js)
		md.Content[i+1] = str
		nested = append(nested, k)
	}
	if len(nested) > 0 {
		changes = append(changes, "writes metadata "+strings.Join(nested, ", ")+" as JSON, since a metadata value is a string")
	}
	return changes
}

// commandNames are the commands in a requires that is a list of them, or
// a map with such a list in bins.
func commandNames(v *yaml.Node) []string {
	if v.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(v.Content); i += 2 {
			if v.Content[i].Value == "bins" {
				return commandNames(v.Content[i+1])
			}
		}
		return nil
	}
	var names []string
	if v.Kind == yaml.SequenceNode {
		for _, c := range v.Content {
			if c.Kind == yaml.ScalarNode && strings.TrimSpace(c.Value) != "" {
				names = append(names, strings.Fields(c.Value)...)
			}
		}
	}
	return names
}

var frontLine = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_-]*):[ \t]*(.*)$`)

// lenientFront reads frontmatter that is not valid YAML as one string per
// top-level "key: value" line; other lines are dropped.
func lenientFront(front []byte) yaml.Node {
	m := &yaml.Node{Kind: yaml.MappingNode}
	for line := range strings.Lines(string(front)) {
		if g := frontLine.FindStringSubmatch(strings.TrimRight(line, "\n")); g != nil {
			m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: g[1]}, &yaml.Node{Kind: yaml.ScalarNode, Tag: strTag, Value: strings.TrimSpace(g[2])})
		}
	}
	return yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{m}}
}

func hasKey(m *yaml.Node, k string) bool {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == k {
			return true
		}
	}
	return false
}

// firstParagraph is the body's first paragraph that is not a heading, on
// one line, cut to fit a description.
func firstParagraph(body []byte) string {
	for p := range strings.SplitSeq(string(body), "\n\n") {
		if p = strings.TrimSpace(p); p != "" && !strings.HasPrefix(p, "#") {
			return oneLine(p, 1024)
		}
	}
	return ""
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func isFile(p string) bool { fi, err := os.Stat(p); return err == nil && fi.Mode().IsRegular() }

// readBin lists the programs of the plugin's bin directory, which a
// runtime puts on PATH: its files that can run. A link is not one; the
// bundle keeps it, but no runtime follows it.
func (r *claudeRead) readBin() {
	entries, err := os.ReadDir(filepath.Join(r.dir, BinDir))
	if err != nil {
		return
	}
	for _, e := range entries {
		if info, ierr := e.Info(); ierr == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			r.p.Bin = append(r.p.Bin, e.Name())
		}
	}
}

func isDir(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }
