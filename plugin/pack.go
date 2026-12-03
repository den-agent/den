package plugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/den-agent/harness/telemetry"
	"github.com/den-agent/harness/workspace"
)

// A plugin bundle is the plugin's files as published, with the reader's
// fixes made in them and ManifestPath added: the one form a runtime reads
// a plugin in, whatever harness it was written for. Its layout is the
// plugin's, so a skill's relative paths into the plugin still lead where
// they did.
const (
	// ManifestDir holds what a bundle adds to the plugin's files: the
	// manifest, and the skills made from parts that are not skills, such
	// as commands.
	ManifestDir = ".agent-plugin"
	// ManifestPath is the bundle's manifest, from the bundle's root.
	ManifestPath = ManifestDir + "/plugin.json"
	// ManifestFormat is the version of the manifest's format.
	ManifestFormat = 1
	// BinDir is the directory at a bundle's root whose programs a runtime
	// puts on PATH, as Claude Code does with a plugin's bin.
	BinDir = "bin"
	// MaxBundle is the most file content a plugin bundle may have.
	MaxBundle = 256 << 20
)

// Manifest is a plugin bundle's ManifestPath: what a runtime reads of the
// plugin. Every path in it is from the bundle's root, with "/" between
// its parts.
type Manifest struct {
	Format      int             `json:"format"`
	Name        string          `json:"name"`
	Version     string          `json:"version,omitempty"`
	Description string          `json:"description,omitempty"`
	Skills      []ManifestSkill `json:"skills,omitempty"`
	Context     []ManifestFile  `json:"context,omitempty"`
}

// ManifestSkill is one of the bundle's skills: its directory holds its
// SKILL.md.
type ManifestSkill struct {
	Name     string   `json:"name"`
	Path     string   `json:"path"` // "." for a plugin that is one skill
	When     string   `json:"when"`
	Requires []string `json:"requires,omitempty"`
}

// ManifestFile is a file of the bundle with a name, such as a context's.
type ManifestFile struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// The variables a bundle's SKILL.md may use, which a runtime fills in
// when it gives the model the skill: the plugin's directory and the
// skill's. A reader turns its harness's own into these (Plugin.Vars).
const (
	VarPluginRoot = "${PLUGIN_ROOT}"
	VarSkillDir   = "${SKILL_DIR}"
)

// Pack writes the plugin's bundle to w and returns its digest. It reads
// the plugin's directory and the skills Read made under work, so it runs
// before the caller removes work. The same plugin read twice packs to
// the same bytes. A plugin whose files already have a ManifestDir is
// refused: that name is the bundle's.
func Pack(ctx context.Context, p Plugin, w io.Writer) (digest string, err error) {
	_, span := telemetry.Start(ctx, "pack plugin")
	defer func() { telemetry.End(span, err) }()
	span.SetAttributes(telemetry.PluginName.String(p.Name))
	if p.Dir == "" {
		return "", errors.New("plugin: Pack needs a Plugin that Read returned")
	}
	if _, err = os.Lstat(filepath.Join(p.Dir, ManifestDir)); err == nil {
		return "", fmt.Errorf("plugin: %s has a %s of its own", p.Name, ManifestDir)
	}
	stage, err := os.MkdirTemp("", "plugin-pack-")
	if err != nil {
		return "", err
	}
	defer func() { _ = workspace.RemoveAll(stage) }()
	// Every write goes through dst, so a link among the plugin's files
	// cannot lead one outside the stage.
	dst, err := os.OpenRoot(stage)
	if err != nil {
		return "", err
	}
	defer func() { _ = dst.Close() }()
	if err = copyTree(p.Dir, dst, "."); err != nil {
		return "", err
	}
	m := Manifest{Format: ManifestFormat, Name: p.Name, Version: p.Version, Description: p.Description}
	vars := strings.NewReplacer(p.vars()...)
	for _, s := range p.Skills {
		rel := bundlePath(p.Dir, s)
		if err = placeSkill(s, dst, rel, vars); err != nil {
			return "", fmt.Errorf("plugin: %s: %w", s.From, err)
		}
		m.Skills = append(m.Skills, ManifestSkill{Name: s.Name, Path: rel, When: s.When, Requires: s.Requires})
	}
	for _, c := range p.Context {
		m.Context = append(m.Context, ManifestFile{Name: c.Name, Path: c.From})
	}
	js, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return "", err
	}
	if err = dst.MkdirAll(ManifestDir, 0o755); err != nil {
		return "", err
	}
	if err = dst.WriteFile(ManifestPath, append(js, '\n'), 0o644); err != nil {
		return "", err
	}
	h := sha256.New()
	if err = workspace.PackRootStable(dst, io.MultiWriter(w, h), MaxBundle); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// vars are the replacements, old then new, that turn the reader's
// harness's variables into the bundle's.
func (p Plugin) vars() []string {
	pairs := make([]string, 0, 2*len(p.Vars))
	for _, k := range sortedKeys(p.Vars) {
		pairs = append(pairs, k, p.Vars[k])
	}
	return pairs
}

// bundlePath is where a skill's directory is in the bundle: where it is
// in the plugin, or, for a skill made from another part (a command),
// under ManifestDir/skills by its name.
func bundlePath(root string, s Skill) string {
	if s.From == skillFile {
		return "."
	}
	if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(s.From))); err == nil && info.IsDir() {
		return path.Clean(s.From)
	}
	return ManifestDir + "/skills/" + s.Name
}

// placeSkill writes the skill as Read left it at dir in dst: its
// SKILL.md, fixed and with its variables replaced, and, for a skill Read
// made, its other files.
func placeSkill(s Skill, dst *os.Root, dir string, vars *strings.Replacer) error {
	if err := dst.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	file := path.Join(dir, skillFile)
	if _, err := dst.Lstat(file); errors.Is(err, fs.ErrNotExist) {
		if err := copyTree(s.Dir, dst, dir); err != nil {
			return err
		}
	}
	data, err := os.ReadFile(filepath.Join(s.Dir, skillFile))
	if err != nil {
		return err
	}
	return dst.WriteFile(file, []byte(vars.Replace(string(data))), 0o644)
}

// copyTree copies the files under src into dst at dir, links as links
// and the executable bit of a mode. Both sides go through an [os.Root],
// so nothing outside src is read and nothing outside dst written. A .git
// directory is left out: it is the checkout's, not the plugin's.
func copyTree(src string, dst *os.Root, dir string) error {
	root, err := os.OpenRoot(src)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		to := path.Join(dir, rel)
		switch {
		case d.IsDir() && d.Name() == ".git" && rel != ".":
			return filepath.SkipDir
		case d.IsDir():
			return dst.MkdirAll(to, 0o755)
		case d.Type()&fs.ModeSymlink != 0:
			target, err := root.Readlink(rel)
			if err != nil {
				return err
			}
			return dst.Symlink(target, to)
		case d.Type().IsRegular():
			return copyFile(root, rel, dst, to)
		default: // sockets, pipes, devices: a bundle has none
			return nil
		}
	})
}

func copyFile(src *os.Root, rel string, dst *os.Root, to string) (err error) {
	in, err := src.Open(rel)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	mode := fs.FileMode(0o644)
	if info.Mode()&0o111 != 0 {
		mode = 0o755
	}
	out, err := dst.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
	}()
	_, err = io.Copy(out, in)
	return err
}
