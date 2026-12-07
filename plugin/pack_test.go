package plugin

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/den-agent/harness/skills"
	"github.com/den-agent/harness/workspace"
)

// Each plugin in testdata packs to its golden bundle: every file with its
// mode and a hash, the manifest, and each SKILL.md that differs from the
// plugin's own file at that path, which are the reader's fixes and the
// variables it turned into the bundle's.
// F-PLUG-04.
func TestPack(t *testing.T) {
	for _, name := range plugins {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join("testdata", name)
			bundle, _ := packed(t, dir)
			golden(t, name+".bundle.golden", []byte(describe(t, dir, bundle)))
		})
	}
}

// A bundle is the same bytes on every read and pack; packing changes no
// file of the plugin; every skill the manifest lists is one a turn takes,
// named as the reader named it.
// F-PLUG-04 5.
func TestPackIsStable(t *testing.T) {
	for _, name := range plugins {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join("testdata", name)
			before := files(t, dir)
			bundle, a := packed(t, dir)
			_, b := packed(t, dir)
			if a != b {
				t.Errorf("digests %s and %s", a, b)
			}
			if after := files(t, dir); fmt.Sprint(before) != fmt.Sprint(after) {
				t.Error("the plugin's own files changed")
			}
			m := manifest(t, bundle)
			for _, s := range m.Skills {
				sk, err := skills.Read(filepath.Join(bundle, filepath.FromSlash(s.Path)))
				if err != nil || sk.Name != s.Name || sk.When() != s.When {
					t.Errorf("%s: %+v %v", s.Path, sk, err)
				}
			}
		})
	}
}

// A plugin that has a directory of the bundle's own name is refused, and
// a Plugin that Read did not return cannot be packed.
// F-PLUG-04 E1, E2.
func TestPackRefuses(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("testdata", "bare"))); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, ManifestDir), 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := Read(t.Context(), dir, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Pack(t.Context(), p, new(bytes.Buffer)); err == nil || !strings.Contains(err.Error(), ManifestDir) {
		t.Errorf("own %s: %v", ManifestDir, err)
	}
	if _, err := Pack(t.Context(), Plugin{Name: "x"}, new(bytes.Buffer)); err == nil {
		t.Error("a Plugin with no Dir packed")
	}
}

// packed reads and packs the plugin in dir, and unpacks the bundle into a
// directory it returns with the digest.
func packed(t *testing.T, dir string) (bundle, digest string) {
	t.Helper()
	p, err := Read(t.Context(), dir, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if digest, err = Pack(t.Context(), p, &buf); err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(buf.Bytes()); "sha256:"+hex.EncodeToString(sum[:]) != digest {
		t.Errorf("digest %s is not the bundle's", digest)
	}
	bundle = t.TempDir()
	if err := workspace.Extract(&buf, bundle, workspace.Limits{Bytes: MaxBundle, Entries: 10000}); err != nil {
		t.Fatal(err)
	}
	return bundle, digest
}

func manifest(t *testing.T, bundle string) Manifest {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(bundle, filepath.FromSlash(ManifestPath)))
	if err != nil {
		t.Fatal(err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// describe lists the bundle's entries, its manifest, and the SKILL.md
// files that are not the plugin's own.
func describe(t *testing.T, dir, bundle string) string {
	t.Helper()
	var list, changed strings.Builder
	err := filepath.WalkDir(bundle, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == bundle {
			return err
		}
		rel, _ := filepath.Rel(bundle, path)
		rel = filepath.ToSlash(rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			fmt.Fprintf(&list, "%s/\n", rel)
		case info.Mode()&fs.ModeSymlink != 0:
			target, _ := os.Readlink(path)
			fmt.Fprintf(&list, "%s -> %s\n", rel, target)
		default:
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			fmt.Fprintf(&list, "%s %s %s\n", rel, info.Mode().Perm(), hex.EncodeToString(sum[:])[:12])
			if d.Name() == skillFile {
				if own, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel))); !bytes.Equal(own, data) {
					fmt.Fprintf(&changed, "--- %s\n%s", rel, data)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	m, err := os.ReadFile(filepath.Join(bundle, filepath.FromSlash(ManifestPath)))
	if err != nil {
		t.Fatal(err)
	}
	return "files:\n" + list.String() + "\nmanifest:\n" + string(m) + "\nSKILL.md not as published:\n" + changed.String()
}

// A skill whose directory is a link out of the plugin is not written
// through: the pack fails, and the place the link leads to is untouched.
// F-PLUG-04 E3.
func TestPackLinkOut(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	skill := "---\nname: away\ndescription: A skill elsewhere.\n---\nBody with ${CLAUDE_SKILL_DIR}.\n"
	if err := os.WriteFile(filepath.Join(outside, skillFile), []byte(skill), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, claudeManifestPath), []byte(`{"name":"links","skills":"./away"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "away")); err != nil {
		t.Fatal(err)
	}
	p, err := Read(t.Context(), dir, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Skills) != 1 {
		t.Fatalf("skills %+v, want the linked one", p.Skills)
	}
	_, err = Pack(t.Context(), p, new(bytes.Buffer))
	if err == nil || !strings.Contains(err.Error(), "away") {
		t.Errorf("packed through a link out of the plugin: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(outside, skillFile)); string(data) != skill {
		t.Errorf("the linked SKILL.md changed:\n%s", data)
	}
}
