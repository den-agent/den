package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/den-agent/harness/skills"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden")

// The plugins in testdata.
var plugins = []string{"full", "bare", "listed", "lenient"}

// Each plugin in testdata reads to its golden report and JSON: the full
// one has every part a Claude Code plugin can have, bare is a single
// SKILL.md at the root with no manifest, listed puts its skills and
// commands where its manifest says, and lenient has skills Claude Code
// reads that the Agent Skills spec does not allow.
// F-PLUG-03 10, A1, A2, A3, A4, A5, A7.
func TestRead(t *testing.T) {
	for _, name := range plugins {
		t.Run(name, func(t *testing.T) {
			p, err := Read(t.Context(), filepath.Join("testdata", name), t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			js, err := json.MarshalIndent(p, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			golden(t, name+".report.golden", []byte(p.Report()))
			golden(t, name+".json.golden", append(js, '\n'))
		})
	}
}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs (go test ./plugin -update to accept):\n%s", name, got)
	}
}

// Every skill read is one a turn takes: it opens with skills.Read and
// bundles to its digest. A skill fixed in a copy leaves the plugin's own
// files as they were, and the digest is the same on every read.
// F-PLUG-03 9.
func TestSkillsAreTurnReady(t *testing.T) {
	for _, name := range plugins {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join("testdata", name)
			before := files(t, dir)
			a, err := Read(t.Context(), dir, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			b, err := Read(t.Context(), dir, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			for i, s := range a.Skills {
				sk, err := skills.Read(s.Dir)
				if err != nil || sk.Name != s.Name {
					t.Errorf("%s: %+v %v", s.From, sk, err)
				}
				var buf bytes.Buffer
				if digest, err := skills.Bundle(s.Dir, &buf); err != nil || digest != s.Digest || digest != b.Skills[i].Digest {
					t.Errorf("%s: digest %s, read %s and %s, %v", s.From, digest, s.Digest, b.Skills[i].Digest, err)
				}
			}
			if after := files(t, dir); !maps.Equal(before, after) {
				t.Error("the plugin's own files changed")
			}
		})
	}
}

// files are the contents of the files under dir, by path.
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	m := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		m[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// A skill's catalog bytes are what the server counts for its line.
func TestCatalogBytes(t *testing.T) {
	s := Skill{Name: "report", When: "Use when asked."}
	if got, want := s.CatalogBytes("shop"), len("- shop:report: Use when asked.\n"); got != want {
		t.Errorf("%d, want %d", got, want)
	}
	if got, want := s.CatalogBytes(""), len("- report: Use when asked.\n"); got != want {
		t.Errorf("no group: %d, want %d", got, want)
	}
}

// A directory in no format is refused, as is a manifest that is not JSON
// and a read whose context is cancelled, and a manifest path cannot leave
// the plugin.
// F-PLUG-03 E1, E2, E3, A3.
func TestNotAPlugin(t *testing.T) {
	if _, err := Read(t.Context(), t.TempDir(), t.TempDir()); err == nil || !strings.Contains(err.Error(), ErrUnknown.Error()) {
		t.Fatalf("empty dir: %v", err)
	}
	bad := t.TempDir()
	if err := os.MkdirAll(filepath.Join(bad, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, claudeManifestPath), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(t.Context(), bad, t.TempDir()); err == nil || !strings.Contains(err.Error(), claudeManifestPath) {
		t.Fatalf("a manifest that is not JSON: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Read(ctx, filepath.Join("testdata", "bare"), t.TempDir()); !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled read: %v", err)
	}
	for _, p := range []string{"../x", "a/../../x", "/etc"} {
		full, err := inside("/plugin", p)
		if p == "/etc" {
			if err != nil || full != "/plugin/etc" {
				t.Errorf("%s: %s %v", p, full, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: %s, want an error", p, full)
		}
	}
}
