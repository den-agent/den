package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/den-agent/harness/skills"
)

// maxManifest is the most of a bundle's manifest that is read.
const maxManifest = 1 << 20

var bundleName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// ReadBundle reads and checks the manifest of an unpacked bundle in dir,
// as a runtime does before it uses the bundle: its format, its name, and
// each skill's directory, which must be in the bundle, reached through no
// link, with a SKILL.md that names the skill as the manifest does. A
// runtime follows none of a bundle's links: they lead somewhere only in
// the sandbox.
func ReadBundle(dir string) (Manifest, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Manifest{}, err
	}
	defer func() { _ = root.Close() }()
	if lerr := noLinks(root, ManifestPath); errors.Is(lerr, fs.ErrNotExist) {
		return Manifest{}, fmt.Errorf("the bundle has no %s", ManifestPath)
	} else if lerr != nil {
		return Manifest{}, lerr
	}
	info, err := root.Lstat(ManifestPath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Manifest{}, fmt.Errorf("the bundle has no %s", ManifestPath)
	case err != nil:
		return Manifest{}, err
	case !info.Mode().IsRegular():
		return Manifest{}, fmt.Errorf("%s is not a file", ManifestPath)
	case info.Size() > maxManifest:
		return Manifest{}, fmt.Errorf("%s is over %dKB", ManifestPath, maxManifest>>10)
	}
	data, err := root.ReadFile(ManifestPath)
	if err != nil {
		return Manifest{}, err
	}
	var m Manifest
	if jerr := json.Unmarshal(data, &m); jerr != nil {
		return Manifest{}, fmt.Errorf("%s: %w", ManifestPath, jerr)
	}
	switch {
	case m.Format != ManifestFormat:
		return Manifest{}, fmt.Errorf("%s: format %d, want %d", ManifestPath, m.Format, ManifestFormat)
	case !bundleName.MatchString(m.Name) || len(m.Name) > maxName:
		return Manifest{}, fmt.Errorf("%s: name %q: want at most 64 lowercase letters, digits and single hyphens", ManifestPath, m.Name)
	}
	seen := map[string]bool{}
	for _, s := range m.Skills {
		if seen[s.Name] {
			return Manifest{}, fmt.Errorf("%s: two skills named %q", ManifestPath, s.Name)
		}
		seen[s.Name] = true
		if serr := checkSkillDir(root, dir, s); serr != nil {
			return Manifest{}, fmt.Errorf("%s: skill %s: %w", ManifestPath, s.Name, serr)
		}
	}
	return m, nil
}

// checkSkillDir checks that a manifest's skill is a skill at its path.
func checkSkillDir(root *os.Root, dir string, s ManifestSkill) error {
	p := path.Clean(s.Path)
	if p != s.Path || path.IsAbs(p) || p == ".." || strings.HasPrefix(p, "../") {
		return fmt.Errorf("path %q: want a clean path inside the bundle", s.Path)
	}
	if err := noLinks(root, path.Join(p, skillFile)); err != nil {
		return err
	}
	sk, err := skills.Read(filepath.Join(dir, filepath.FromSlash(p)))
	if err != nil {
		return err
	}
	if sk.Name != s.Name {
		return fmt.Errorf("its SKILL.md names it %q", sk.Name)
	}
	return nil
}

// noLinks reports an error if a directory on the way to rel, or rel
// itself, is a link.
func noLinks(root *os.Root, rel string) error {
	parts := strings.Split(rel, "/")
	for i := range parts {
		p := strings.Join(parts[:i+1], "/")
		if p == "." {
			continue
		}
		info, err := root.Lstat(p)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("%s does not exist: %w", p, fs.ErrNotExist)
			}
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%s is a link, which the runtime does not follow", p)
		}
	}
	return nil
}

// Skill returns the manifest's skill of a name.
func (m Manifest) Skill(name string) (ManifestSkill, bool) {
	for _, s := range m.Skills {
		if s.Name == name {
			return s, true
		}
	}
	return ManifestSkill{}, false
}
