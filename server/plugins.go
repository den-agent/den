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

// pluginSkills returns the skills of the turn's plugins as a turn's
// skills: each named plugin:skill, with its plugin's digest, so the
// catalog, the checks and the loads treat them as any grouped skill.
func pluginSkills(plugins []api.Plugin) []api.Skill {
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
// whose checks their skills then pass with. It returns what is wrong, or
// "" if nothing is.
func (s *Server) checkPlugins(plugins []api.Plugin, loose []api.Skill, sources []api.Source) string {
	if len(plugins) == 0 {
		return ""
	}
	if s.cfg.Skills == nil && slices.ContainsFunc(plugins, func(p api.Plugin) bool { return len(p.Skills) > 0 }) {
		return "this runtime has no skill store, so it takes no plugins' skills"
	}
	if slices.ContainsFunc(sources, func(src api.Source) bool { return src.Name == api.PluginSource }) {
		return fmt.Sprintf("source %q: the name is the one den asks the caller for plugins' bundles by", api.PluginSource)
	}
	for _, p := range plugins {
		for _, c := range p.Context {
			switch {
			case c.Name == "" || len(c.Name) > 64 || strings.ContainsAny(c.Name, "\"\n<>"):
				return fmt.Sprintf("plugin %s: context name %q: want one line of at most 64 bytes, without \" < >", p.Name, c.Name)
			case strings.TrimSpace(c.Text) == "":
				return fmt.Sprintf("plugin %s: context %s has no text", p.Name, c.Name)
			}
		}
	}
	if size := pluginContextBytes(plugins); size > api.MaxPluginContext {
		return fmt.Sprintf("the plugins' context is %d bytes, over %d: it is in every request", size, api.MaxPluginContext)
	}
	seen := map[string]bool{}
	for _, p := range plugins {
		switch {
		case !pluginName.MatchString(p.Name) || len(p.Name) > 64:
			return fmt.Sprintf("plugin name %q: want at most 64 lowercase letters, digits and single hyphens", p.Name)
		case !pluginDigest.MatchString(p.Digest):
			return fmt.Sprintf("plugin %s: digest %q: want sha256:<64 hex digits>", p.Name, p.Digest)
		case seen[p.Name]:
			return fmt.Sprintf("two plugins named %q", p.Name)
		}
		seen[p.Name] = true
	}
	// A plugin is at SkillDir/plugin, so no skill of the turn's own may be
	// there or under it.
	for _, r := range loose {
		if seen[r.Name] || seen[skills.Group(r.Name)] {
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
// have none.
func contextSection(plugins []api.Plugin) string {
	type block struct{ Plugin, Name, Text string }
	var blocks []block
	for _, p := range plugins {
		for _, c := range p.Context {
			blocks = append(blocks, block{p.Name, c.Name, strings.TrimSpace(c.Text)})
		}
	}
	if len(blocks) == 0 {
		return ""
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
// directory, at the plugin's root.
func pluginBin(name string) string {
	return SkillDir + "/" + name + "/" + plugin.BinDir
}

// pluginLoad is one of the turn's plugins, placed at SkillDir/name on the
// first load of one of its skills. A load that failed is tried again on
// the next.
type pluginLoad struct {
	ref api.Plugin

	mu     sync.Mutex
	placed bool
	m      plugin.Manifest
}

// placePluginSkill places a plugin's skill: the plugin first, if it is not
// placed yet, then the skill at its path in the plugin. It returns the
// skill, its directory in the sandbox, and what to fill in its SKILL.md
// with: plugin.VarPluginRoot and plugin.VarSkillDir.
func (l *skillLoader) placePluginSkill(ctx context.Context, p *pluginLoad, ref api.Skill) (sk skills.Skill, in string, vars *strings.Replacer, err error) {
	ctx, span := telemetry.Start(ctx, "load skill", telemetry.SkillName.String(ref.Name), telemetry.PluginName.String(p.ref.Name), telemetry.PluginDigest.String(p.ref.Digest))
	defer func() { telemetry.End(span, err) }()
	m, err := l.placePlugin(ctx, p)
	if err != nil {
		return skills.Skill{}, "", nil, err
	}
	ms, ok := m.Skill(skills.Base(ref.Name))
	if !ok {
		return skills.Skill{}, "", nil, fmt.Errorf("the plugin %s has no skill %s", p.ref.Name, skills.Base(ref.Name))
	}
	rel := path.Join(p.ref.Name, ms.Path)
	if sk, err = skills.Read(filepath.Join(l.dir, filepath.FromSlash(rel))); err != nil {
		return skills.Skill{}, "", nil, err
	}
	if missing := l.missing(sk.Requires()); missing != "" {
		return skills.Skill{}, "", nil, fmt.Errorf("it needs %s, which this image lacks", missing)
	}
	sk.Name = ref.Name
	root, in := SkillDir+"/"+p.ref.Name, SkillDir+"/"+rel
	return sk, in, strings.NewReplacer(plugin.VarPluginRoot, root, plugin.VarSkillDir, in), nil
}

// placePlugin gets a plugin's bundle if the store lacks it, checks it and
// places it at SkillDir/name, once a turn. It returns its manifest.
func (l *skillLoader) placePlugin(ctx context.Context, p *pluginLoad) (plugin.Manifest, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.placed {
		return p.m, nil
	}
	cached := l.store.Has(p.ref.Digest)
	trace.SpanFromContext(ctx).SetAttributes(telemetry.PluginCached.Bool(cached))
	if !cached {
		u, err := l.askURL(ctx, api.PluginSource, api.PluginURLTool, api.Plugin{Name: p.ref.Name, Digest: p.ref.Digest})
		if err != nil {
			return plugin.Manifest{}, err
		}
		if problem := l.store.CheckURL(u); problem != "" {
			return plugin.Manifest{}, fmt.Errorf("the caller's url for its plugin: %s", problem)
		}
		if err = l.fetchPlugin(ctx, p.ref, u); err != nil {
			return plugin.Manifest{}, err
		}
	}
	dir, err := l.store.BundleDir(p.ref.Digest)
	if err != nil {
		return plugin.Manifest{}, err
	}
	m, err := plugin.ReadBundle(dir)
	if err != nil {
		return plugin.Manifest{}, fmt.Errorf("the plugin %s: %w", p.ref.Name, err)
	}
	if err = skills.PlaceDir(dir, l.dir, p.ref.Name); err != nil {
		return plugin.Manifest{}, err
	}
	p.placed, p.m = true, m
	return m, nil
}

// fetchPlugin fetches a plugin's bundle into the store, in a span of its
// own, refusing one whose manifest is not right.
func (l *skillLoader) fetchPlugin(ctx context.Context, ref api.Plugin, u string) (err error) {
	ctx, span := telemetry.Start(ctx, "fetch plugin", telemetry.PluginName.String(ref.Name), telemetry.PluginDigest.String(ref.Digest))
	defer func() { telemetry.End(span, err) }()
	return l.store.FetchBundle(ctx, ref.Digest, u, func(dir string) error {
		_, err := plugin.ReadBundle(dir)
		return err
	})
}
