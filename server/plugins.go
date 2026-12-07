package server

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/plugin"
	"github.com/den-agent/harness/skills"
	"github.com/den-agent/harness/telemetry"
	"go.opentelemetry.io/otel/trace"
)

var (
	pluginName   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	pluginDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

const (
	maxPluginName  = 64 // characters of a plugin's name
	maxContextName = 64 // bytes of a context block's name
)

// pluginSkills returns the skills of the turn's plugins as a turn's
// skills, each named plugin:skill with its plugin's digest: F-SKILL-01's
// step 1 and F-PLUG-01's step 6.
func pluginSkills(plugins []api.Plugin) []api.Skill {
	// F-SKILL-01 1.
	// F-PLUG-01 6.
	var refs []api.Skill
	for _, p := range plugins {
		for _, s := range p.Skills {
			refs = append(refs, api.Skill{Name: p.Name + ":" + s.Name, Digest: p.Digest, When: s.When, Requires: s.Requires})
		}
	}
	return refs
}

// hasPluginSkill reports whether one of refs is a plugin's.
func hasPluginSkill(refs []api.Skill, plugins []api.Plugin) bool {
	return slices.ContainsFunc(refs, func(r api.Skill) bool {
		return slices.ContainsFunc(plugins, func(p api.Plugin) bool { return p.Name == skills.Group(r.Name) })
	})
}

// checkPlugins checks a turn's plugins, beside its own skills (loose),
// whose checks their skills then pass with: F-PLUG-01's steps 1 to 5. It
// returns what is wrong, or "" if nothing is.
func (s *Server) checkPlugins(plugins []api.Plugin, loose []api.Skill, sources []api.Source) string {
	if len(plugins) == 0 {
		return "" // A3
	}
	// 1.
	if s.cfg.Skills == nil && slices.ContainsFunc(plugins, func(p api.Plugin) bool { return len(p.Skills) > 0 }) { // A1
		return "this runtime has no skill store, so it takes no plugins' skills" // E1
	}
	if slices.ContainsFunc(sources, func(src api.Source) bool { return src.Name == api.PluginSource }) {
		return fmt.Sprintf("source %q: the name is the one den asks the caller for plugins' bundles by", api.PluginSource) // E2
	}
	// 2.
	for _, p := range plugins {
		for _, c := range p.Context {
			switch {
			// E3
			case c.Name == "" || len(c.Name) > maxContextName || strings.ContainsAny(c.Name, "\"\n<>"):
				return fmt.Sprintf("plugin %s: context name %q: want one line of at most 64 bytes, without \" < >", p.Name, c.Name)
			case strings.TrimSpace(c.Text) == "":
				return fmt.Sprintf("plugin %s: context %s has no text", p.Name, c.Name)
			}
		}
	}
	// 3.
	if size := pluginContextBytes(plugins); size > api.MaxPluginContext {
		return fmt.Sprintf("the plugins' context is %d bytes, over %d: it is in every request", size, api.MaxPluginContext) // E4
	}
	// 4.
	seen := map[string]bool{}
	for _, p := range plugins {
		switch {
		// E5
		case !pluginName.MatchString(p.Name) || len(p.Name) > maxPluginName:
			return fmt.Sprintf("plugin name %q: want at most 64 lowercase letters, digits and single hyphens", p.Name)
		case !pluginDigest.MatchString(p.Digest):
			return fmt.Sprintf("plugin %s: digest %q: want sha256:<64 hex digits>", p.Name, p.Digest)
		case seen[p.Name]:
			return fmt.Sprintf("two plugins named %q", p.Name)
		}
		seen[p.Name] = true
	}
	// 5.
	for _, r := range loose {
		if seen[r.Name] || seen[skills.Group(r.Name)] {
			// E6
			return fmt.Sprintf("skill %q and plugin %q are both in %s", r.Name, clash(r.Name), agent.SkillPath(clash(r.Name)))
		}
	}
	return ""
}

// pluginContextBytes is how much text the plugins' context has.
func pluginContextBytes(plugins []api.Plugin) int {
	n := 0
	for _, p := range plugins {
		for _, c := range p.Context {
			n += len(c.Text)
		}
	}
	return n
}

// contextSection is the system prompt's section of the plugins' context,
// below the instructions, the harness's and the skills', or "" if they
// have none: F-PLUG-01's step 7.
func contextSection(plugins []api.Plugin) string {
	// 7. · R-PLUG-05
	type block struct{ Plugin, Name, Text string }
	var blocks []block
	for _, p := range plugins {
		for _, c := range p.Context {
			blocks = append(blocks, block{p.Name, c.Name, strings.TrimSpace(c.Text)})
		}
	}
	if len(blocks) == 0 {
		return "" // A2
	}
	return render("context.tmpl", map[string]any{"Blocks": blocks})
}

// clash is the part of a skill's name a plugin's name could clash with:
// its group, or its name when it has none.
func clash(name string) string {
	if g := skills.Group(name); g != "" {
		return g
	}
	return name
}

// pluginBin is where a plugin's commands are in the sandbox: its bin
// directory, at the plugin's root. The turn puts it on PATH, F-PLUG-01's
// step 8.
func pluginBin(name string) string {
	// 8. · R-PLUG-03
	return SkillDir + "/" + name + "/" + plugin.BinDir
}

// pluginLoad is one of the turn's plugins, placed at SkillDir/name on the
// first load of one of its skills (F-PLUG-02).
type pluginLoad struct {
	ref api.Plugin

	mu     sync.Mutex
	placed bool
	m      plugin.Manifest
}

// placePluginSkill places a plugin's skill: the plugin first, if it is not
// placed yet, then the skill at its path in the plugin. It returns the
// skill, its directory in the sandbox, and what to fill in its SKILL.md
// with: plugin.VarPluginRoot and plugin.VarSkillDir. It is F-PLUG-02.
func (l *skillLoader) placePluginSkill(ctx context.Context, p *pluginLoad, ref api.Skill) (sk skills.Skill, in string, vars *strings.Replacer, err error) {
	ctx, span := telemetry.Start(ctx, "load skill", telemetry.SkillName.String(ref.Name), telemetry.PluginName.String(p.ref.Name), telemetry.PluginDigest.String(p.ref.Digest))
	defer func() { telemetry.End(span, err) }()
	// 1.
	m, err := l.placePlugin(ctx, p)
	if err != nil {
		return skills.Skill{}, "", nil, err
	}
	// 7.
	ms, ok := m.Skill(skills.Base(ref.Name))
	if !ok {
		return skills.Skill{}, "", nil, fmt.Errorf("the plugin %s has no skill %s", p.ref.Name, skills.Base(ref.Name)) // E5
	}
	rel := path.Join(p.ref.Name, ms.Path)
	if sk, err = skills.Read(filepath.Join(l.dir, filepath.FromSlash(rel))); err != nil {
		return skills.Skill{}, "", nil, err
	}
	// 8.
	if missing := l.missing(sk.Requires()); missing != "" {
		return skills.Skill{}, "", nil, fmt.Errorf("it needs %s, which this image lacks", missing) // E6
	}
	sk.Name = ref.Name
	// 9. · R-PLUG-02
	root, in := SkillDir+"/"+p.ref.Name, SkillDir+"/"+rel
	return sk, in, strings.NewReplacer(plugin.VarPluginRoot, root, plugin.VarSkillDir, in), nil
}

// placePlugin gets a plugin's bundle if the store lacks it, checks it and
// places it at SkillDir/name, once a turn: F-PLUG-02's steps 1 to 6. It
// returns its manifest. Only a placing that worked is kept.
func (l *skillLoader) placePlugin(ctx context.Context, p *pluginLoad) (plugin.Manifest, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.placed {
		return p.m, nil // A1
	}
	cached := l.store.Has(p.ref.Digest) // A2
	trace.SpanFromContext(ctx).SetAttributes(telemetry.PluginCached.Bool(cached))
	if !cached {
		// 2.
		u, err := l.askURL(ctx, api.PluginSource, api.PluginURLTool, api.Plugin{Name: p.ref.Name, Digest: p.ref.Digest})
		if err != nil {
			return plugin.Manifest{}, err // E1
		}
		// 3.
		if problem := l.store.CheckURL(u); problem != "" {
			return plugin.Manifest{}, fmt.Errorf("the caller's url for its plugin: %s", problem) // E2
		}
		// 4.
		if err = l.fetchPlugin(ctx, p.ref, u); err != nil {
			return plugin.Manifest{}, err // E3, E4
		}
	}
	dir, err := l.store.BundleDir(p.ref.Digest)
	if err != nil {
		return plugin.Manifest{}, err
	}
	// 5.
	m, err := plugin.ReadBundle(dir)
	if err != nil {
		return plugin.Manifest{}, fmt.Errorf("the plugin %s: %w", p.ref.Name, err) // E4
	}
	// 6. · R-PLUG-01
	if err = skills.PlaceDir(dir, l.dir, p.ref.Name); err != nil {
		return plugin.Manifest{}, err
	}
	p.placed, p.m = true, m
	return m, nil
}

// fetchPlugin fetches a plugin's bundle into the store, in a span of its
// own, refusing one whose manifest is not right (F-PLUG-02's step 4).
func (l *skillLoader) fetchPlugin(ctx context.Context, ref api.Plugin, u string) (err error) {
	ctx, span := telemetry.Start(ctx, "fetch plugin", telemetry.PluginName.String(ref.Name), telemetry.PluginDigest.String(ref.Digest))
	defer func() { telemetry.End(span, err) }()
	return l.store.FetchBundle(ctx, ref.Digest, u, func(dir string) error {
		_, err := plugin.ReadBundle(dir)
		return err
	})
}
