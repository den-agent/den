package plugin

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A packed bundle reads back to the manifest Pack wrote.
// F-PLUG-02 5.
func TestReadBundle(t *testing.T) {
	for _, name := range plugins {
		t.Run(name, func(t *testing.T) {
			bundle, _ := packed(t, filepath.Join("testdata", name))
			m, err := ReadBundle(bundle)
			if err != nil {
				t.Fatal(err)
			}
			if want := manifest(t, bundle); m.Name != want.Name || len(m.Skills) != len(want.Skills) {
				t.Errorf("read %+v, want %+v", m, want)
			}
		})
	}
}

// A bundle whose manifest is missing, of another format, or names a skill
// that is not at its path, outside the bundle, behind a link, or by
// another name, is refused.
// F-PLUG-02 E4.
func TestReadBundleRefuses(t *testing.T) {
	skill := "---\nname: report\ndescription: Reports.\n---\nBody.\n"
	for name, c := range map[string]struct {
		manifest string
		files    map[string]string
		links    map[string]string
		want     string
	}{
		"no manifest":       {"", nil, nil, "has no " + ManifestPath},
		"another format":    {`{"format": 2, "name": "p"}`, nil, nil, "format 2"},
		"a bad name":        {`{"format": 1, "name": "P"}`, nil, nil, `name "P"`},
		"no skill there":    {`{"format": 1, "name": "p", "skills": [{"name": "report", "path": "skills/report"}]}`, nil, nil, "does not exist"},
		"a path outside":    {`{"format": 1, "name": "p", "skills": [{"name": "report", "path": "../report"}]}`, nil, nil, "inside the bundle"},
		"an unclean path":   {`{"format": 1, "name": "p", "skills": [{"name": "report", "path": "skills/../report"}]}`, nil, nil, "clean path"},
		"another name":      {`{"format": 1, "name": "p", "skills": [{"name": "other", "path": "skills/report"}]}`, map[string]string{"skills/report/SKILL.md": skill}, nil, `names it "report"`},
		"two of a name":     {`{"format": 1, "name": "p", "skills": [{"name": "report", "path": "skills/report"}, {"name": "report", "path": "skills/report"}]}`, map[string]string{"skills/report/SKILL.md": skill}, nil, "two skills"},
		"a link on the way": {`{"format": 1, "name": "p", "skills": [{"name": "report", "path": "skills/report"}]}`, map[string]string{"real/report/SKILL.md": skill}, map[string]string{"skills": "real"}, "is a link"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			files := maps.Clone(c.files)
			if files == nil {
				files = map[string]string{}
			}
			if c.manifest != "" {
				files[ManifestPath] = c.manifest
			}
			for p, content := range files {
				full := filepath.Join(dir, filepath.FromSlash(p))
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for link, target := range c.links {
				if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := ReadBundle(dir); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error %v, want one with %q", err, c.want)
			}
		})
	}
}
