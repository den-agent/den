package server

import (
	"bytes"
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/client"
	"github.com/den-agent/den/plugin"
	"github.com/den-agent/den/sandbox"
	"github.com/den-agent/den/skills"
)

// pluginBundle reads a Claude Code plugin made of files and packs it, as a
// caller's import does. It returns the plugin as a turn names it, under
// name, and its bundle.
func pluginBundle(t *testing.T, name string, files map[string]string) (ref api.Plugin, bundle []byte) {
	t.Helper()
	dir := t.TempDir()
	for p, content := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	p, err := plugin.Read(t.Context(), dir, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	digest, err := plugin.Pack(t.Context(), p, &buf)
	if err != nil {
		t.Fatal(err)
	}
	ref = api.Plugin{Name: name, Digest: digest}
	for _, s := range p.Skills {
		ref.Skills = append(ref.Skills, api.PluginSkill{Name: s.Name, When: s.When, Requires: s.Requires})
	}
	return ref, buf.Bytes()
}

// pluginURLs is the PluginURLs source of a caller whose bundles are in b,
// which counts how often it is asked, by plugin.
func (b *bucket) pluginURLs(asked map[string]int) *client.Source {
	var mu sync.Mutex
	return client.PluginURLs(func(_ context.Context, p api.Plugin) (string, error) {
		mu.Lock()
		asked[p.Name]++
		mu.Unlock()
		if len(p.Skills) != 0 {
			return "", nil // the call's input is the plugin without its skills
		}
		return b.URL + "/" + strings.TrimPrefix(p.Digest, "sha256:") + "?X-Amz-Signature=secret", nil
	})
}

// shopPlugin is a plugin whose two skills run a script at its root, one
// by the variable Claude Code fills in and one by a path relative to the
// skill, and read a file of the other skill.
var shopPlugin = map[string]string{
	".claude-plugin/plugin.json": `{"name": "shoptools", "version": "1.0.0"}`,
	"scripts/price":              "#!/bin/sh\necho \"price of $1: 12 EUR\"\n",
	"bin/shop-price":             "#!/bin/sh\nexec \"$(dirname \"$0\")/../scripts/price\" \"$@\"\n",
	"skills/pricing/SKILL.md":    "---\nname: pricing\ndescription: Use when asked what an item costs.\n---\nRun `${CLAUDE_PLUGIN_ROOT}/scripts/price <item>`. This skill is in ${CLAUDE_SKILL_DIR}.\n",
	"skills/quotes/SKILL.md":     "---\nname: quotes\ndescription: Use when asked for a quote.\n---\nRun `../../scripts/price <item>` from this skill's directory, and word it as ../pricing/SKILL.md says.\n",
}

// A turn's plugin is listed by its skills, as plugin:skill, and nothing of
// it is fetched until the model loads one: the runtime asks the caller for
// the plugin's URL, places the whole plugin at /skills/<plugin>, and the
// skill tool's result is the skill's SKILL.md at its path in the plugin,
// with the plugin's variables filled in. The plugin's bin is on PATH. Its
// other skill loads without asking again, and in the next turn the
// plugin's command runs without a load: the history's skills are placed
// again, from the store, before any command.
// F-PLUG-01.
// F-PLUG-02 9, A1.
// F-SKILL-03.
func TestPlugins(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	shop, bundle := pluginBundle(t, "shop", shopPlugin)
	b := newBucket(t, bundle)
	m := &script{steps: []string{
		"skill shop:pricing", "$ /skills/shop/scripts/price mug", "skill shop:quotes", "$ cd /skills/shop/skills/quotes && ../../scripts/price cup && ls ../pricing", "ok",
		"$ shop-price cup", "ok again",
	}}
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}, Skills: &skills.Store{Cache: t.TempDir(), Origins: []string{b.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	msg := agent.Message{Role: agent.RoleUser, Content: "price a mug"}
	req := api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{msg}, Plugins: []api.Plugin{shop}}
	asked := map[string]int{}
	_, res := start(t, hs.URL, req, b.pluginURLs(asked))
	if res.Error != "" || len(res.SkillErrors) != 0 {
		t.Fatalf("result %+v", res)
	}
	got := toolResults(res.Messages)
	want := []string{
		"[loaded into /skills/shop/skills/pricing; the paths in its SKILL.md are relative to it]\n---\nname: pricing\ndescription: Use when asked what an item costs.\n---\nRun `/skills/shop/scripts/price <item>`. This skill is in /skills/shop/skills/pricing.",
		"price of mug: 12 EUR\n[exit code 0]",
		"[loaded into /skills/shop/skills/quotes; the paths in its SKILL.md are relative to it]\n---\nname: quotes\ndescription: Use when asked for a quote.\n---\nRun `../../scripts/price <item>` from this skill's directory, and word it as ../pricing/SKILL.md says.",
		"price of cup: 12 EUR\nSKILL.md\n[exit code 0]",
	}
	if strings.Join(got, "\n§\n") != strings.Join(want, "\n§\n") {
		t.Fatalf("tool results:\n%s", strings.Join(got, "\n§\n"))
	}
	if asked["shop"] != 1 {
		t.Errorf("asked for the plugin %d times, want 1", asked["shop"])
	}
	if sys := m.reqs[0].System; !strings.Contains(sys, "files are under /skills, in the directory the skill tool's result names, and are read-only.") || !strings.HasSuffix(sys, "\n\n- shop:pricing: Use when asked what an item costs.\n- shop:quotes: Use when asked for a quote.\n</skills>") {
		t.Fatalf("system prompt:\n%s", sys)
	}

	req.History = append(res.Messages[:0:0], req.History...)
	req.History = append(req.History, res.Messages...)
	req.History = append(req.History, agent.Message{Role: agent.RoleUser, Content: "and a cup?"})
	_, res = start(t, hs.URL, req, b.pluginURLs(asked))
	if got := toolResults(res.Messages); res.Error != "" || asked["shop"] != 1 || len(got) != 1 || got[0] != "price of cup: 12 EUR\n[exit code 0]" {
		t.Fatalf("second turn: %+v, asked %d", res, asked["shop"])
	}
}

// A plugin is refused where it would share a directory with one of the
// turn's own skills, with context that has no name or text or is over its
// cap, under a name that is not a name, with a source of the runtime's
// own name, with skills on a runtime with no skill store, or without the
// caller's PluginURLs; a skill
// its bundle does not have fails to load, and the model reads why.
// F-PLUG-01 E1, E2, E3, E4, E5, E6.
// F-PLUG-02 E5.
// F-SKILL-01 E3.
func TestPluginsRefused(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	shop, bundle := pluginBundle(t, "shop", shopPlugin)
	b := newBucket(t, bundle)
	m := &script{steps: []string{"skill shop:gone", "ok"}}
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}, Skills: &skills.Store{Cache: t.TempDir(), Origins: []string{b.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	turn := func(plugins []api.Plugin, refs ...api.Skill) api.TurnRequest {
		return api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{{Role: agent.RoleUser, Content: "go"}}, Plugins: plugins, Skills: refs}
	}
	lone := api.Skill{Digest: shop.Digest, When: "x"}
	for name, req := range map[string]api.TurnRequest{
		"a skill named as the plugin":   turn([]api.Plugin{shop}, api.Skill{Name: "shop", Digest: lone.Digest, When: lone.When}),
		"a skill in the plugin's group": turn([]api.Plugin{shop}, api.Skill{Name: "shop:extra", Digest: lone.Digest, When: lone.When}),
		"two plugins of a name":         turn([]api.Plugin{shop, shop}),
		"a plugin name that is not one": turn([]api.Plugin{{Name: "Shop", Digest: shop.Digest}}),
		"a digest that is not one":      turn([]api.Plugin{{Name: "shop", Digest: "sha256:x"}}),
		"a plugin's skill with no when": turn([]api.Plugin{{Name: "shop", Digest: shop.Digest, Skills: []api.PluginSkill{{Name: "pricing"}}}}),
		"a context with no name":        turn([]api.Plugin{{Name: "shop", Digest: shop.Digest, Context: []api.PluginContext{{Text: "x"}}}}),
		"a context with no text":        turn([]api.Plugin{{Name: "shop", Digest: shop.Digest, Context: []api.PluginContext{{Name: "style", Text: " \n"}}}}),
		"context over its cap": turn([]api.Plugin{{Name: "shop", Digest: shop.Digest, Context: []api.PluginContext{
			{Name: "a", Text: strings.Repeat("x", api.MaxPluginContext/2)}, {Name: "b", Text: strings.Repeat("x", api.MaxPluginContext/2+1)},
		}}}),
	} {
		if code, _ := post(t, hs.URL, req); code != api.CodeBadRequest {
			t.Errorf("%s: code %q", name, code)
		}
	}
	withSource := turn([]api.Plugin{shop})
	withSource.Sources = []api.Source{{Name: api.PluginSource}}
	if code, _ := post(t, hs.URL, withSource); code != api.CodeBadRequest {
		t.Errorf("a source named %s: code %q", api.PluginSource, code)
	}
	none, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	hsNone := httptest.NewServer(none)
	defer hsNone.Close()
	if code, _ := post(t, hsNone.URL, turn([]api.Plugin{shop})); code != api.CodeBadRequest {
		t.Errorf("a plugin's skills on a runtime with no skill store: code %q", code)
	}
	c := &client.Client{URL: hs.URL + "/invocations"}
	if _, err := c.Start(t.Context(), turn([]api.Plugin{shop})); err == nil || !strings.Contains(err.Error(), "PluginURLs") {
		t.Errorf("no PluginURLs: %v", err)
	}

	gone := shop
	gone.Skills = append(gone.Skills, api.PluginSkill{Name: "gone", When: "Not in the bundle."})
	_, res := start(t, hs.URL, turn([]api.Plugin{gone}), b.pluginURLs(map[string]int{}))
	if got := toolResults(res.Messages); len(got) != 1 || got[0] != "the skill shop:gone could not be loaded: the plugin shop has no skill gone" || res.SkillErrors["shop:gone"] == "" {
		t.Fatalf("tool results %q, skill errors %v", got, res.SkillErrors)
	}
}

// A plugin's skill fails to load, and the model reads why, when the
// caller gives no URL, when its URL is at an origin the runtime does not
// fetch from, when the fetch fails, and when the skill's SKILL.md needs a command the image
// lacks though the turn did not say so; a lone skill's load fails on such
// a command too.
// F-PLUG-02 E1, E2, E3, E6.
// F-SKILL-02 E7.
func TestPluginLoadFails(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	needs := "---\nname: needs\ndescription: Needs a command.\nmetadata:\n  requires: no-such-command\n---\nRun it.\n"
	needy, bundle := pluginBundle(t, "needy", map[string]string{".claude-plugin/plugin.json": `{"name": "needy"}`, "skills/needs/SKILL.md": needs})
	needy.Skills[0].Requires = nil // as a caller that did not send them
	lone, loneBundle := skillBundle(t, "needs", needs, map[string]string{})
	lone.Requires = nil
	b := newBucket(t, bundle, loneBundle)
	m := &script{steps: []string{"skill needy:needs", "ok", "skill needy:needs", "ok", "skill needy:needs", "ok", "skill needy:needs", "ok", "skill needs", "ok"}}
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}, Skills: &skills.Store{Cache: t.TempDir(), Origins: []string{b.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	turn := api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{{Role: agent.RoleUser, Content: "go"}}, Plugins: []api.Plugin{needy}}
	at := func(u string) *client.Source {
		return client.PluginURLs(func(context.Context, api.Plugin) (string, error) { return u, nil })
	}
	// In this order: once fetched, the bundle is in the store.
	for _, c := range []struct {
		what string
		urls *client.Source
		want string
	}{
		{"a declined url", client.PluginURLs(func(context.Context, api.Plugin) (string, error) { return "", errors.New("no access") }), "the skill needy:needs could not be loaded: the caller could not give its bundle: no access"},
		{"another origin", at("https://elsewhere.example.com/x"), "the skill needy:needs could not be loaded: the caller's url for its plugin: https://elsewhere.example.com is not an origin"},
		{"a failed fetch", at(b.URL + "/missing?X-Amz-Signature=secret"), "the skill needy:needs could not be loaded: fetch " + b.URL + "/missing: 403 Forbidden"},
		{"a missing command", b.pluginURLs(map[string]int{}), "the skill needy:needs could not be loaded: it needs no-such-command, which this image lacks"},
	} {
		_, res := start(t, hs.URL, turn, c.urls)
		if got := toolResults(res.Messages); len(got) != 1 || !strings.HasPrefix(got[0], c.want) || res.SkillErrors["needy:needs"] == "" {
			t.Fatalf("%s: tool results %q, skill errors %v", c.what, got, res.SkillErrors)
		}
	}
	loneTurn := api.TurnRequest{ConversationID: "c", Instructions: "x", History: turn.History, Skills: []api.Skill{lone}}
	_, res := start(t, hs.URL, loneTurn, b.urls(map[string]int{}))
	if got := toolResults(res.Messages); len(got) != 1 || got[0] != "the skill needs could not be loaded: it needs no-such-command, which this image lacks" || res.SkillErrors["needs"] == "" {
		t.Fatalf("a lone skill: tool results %q, skill errors %v", got, res.SkillErrors)
	}
}
