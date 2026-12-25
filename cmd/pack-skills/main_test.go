package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/den-agent/den/api"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func skill(name, extra string) string {
	return "---\nname: " + name + "\ndescription: Work <with> " + name + ".\n" + extra + "---\n\n# x\n"
}

// Each skill is a bundle named by the sha256 of its bytes, and the
// manifest holds what a turn sends for it; packing again changes nothing.
// F-SKILL-06 A1.
func TestPack(t *testing.T) {
	dir, out := t.TempDir(), filepath.Join(t.TempDir(), "dist", "skills")
	write(t, filepath.Join(dir, "docx", "SKILL.md"), skill("docx", "metadata:\n  when: Use for Word.\n  requires: pandoc soffice\n"))
	write(t, filepath.Join(dir, "docx", "scripts", "make.py"), "print(1)\n")
	write(t, filepath.Join(dir, "notes", "SKILL.md"), skill("notes", ""))
	write(t, filepath.Join(dir, "README.md"), "not a skill\n")
	write(t, filepath.Join(dir, ".git", "HEAD"), "not a skill\n")
	var stdout, stderr bytes.Buffer
	if code := run([]string{dir, out}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	first, err := os.ReadFile(filepath.Join(out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var list []entry
	if err := json.Unmarshal(first, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("manifest %s", first)
	}
	for _, e := range list {
		data, err := os.ReadFile(filepath.Join(out, strings.TrimPrefix(e.Digest, "sha256:")+".tar.zst"))
		if err != nil {
			t.Fatal(err)
		}
		if sum := sha256.Sum256(data); e.Digest != "sha256:"+hex.EncodeToString(sum[:]) || e.Bytes != int64(len(data)) {
			t.Errorf("%s: digest %s and %d bytes are not its bundle's", e.Name, e.Digest, e.Bytes)
		}
	}
	if want := (api.Skill{Name: "docx", Digest: list[0].Digest, When: "Use for Word.", Requires: []string{"pandoc", "soffice"}}); !reflect.DeepEqual(list[0].Skill, want) {
		t.Errorf("got %+v, want %+v", list[0].Skill, want)
	}
	if !strings.Contains(string(first), "Work <with> notes.") {
		t.Errorf("the manifest escapes text: %s", first)
	}
	if code := run([]string{dir, out}, &stdout, &stderr); code != 0 {
		t.Fatalf("again: exit %d: %s", code, stderr.String())
	}
	again, _ := os.ReadFile(filepath.Join(out, "manifest.json"))
	files, _ := os.ReadDir(out)
	if !bytes.Equal(first, again) || len(files) != 3 {
		t.Errorf("packing again changed something: %d files\n%s", len(files), again)
	}
}

// What cannot be packed is named, and no manifest is written.
// F-SKILL-06 E1, E3.
func TestPackRefused(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"not a skill": {map[string]string{"broken/x.txt": "x"}, "broken: SKILL.md is not a file"},
		"two of one name": {
			map[string]string{"a/SKILL.md": skill("docx", ""), "b/SKILL.md": skill("docx", "")},
			"b: its skill is named docx, as a's is",
		},
		"none": {map[string]string{"README.md": "x"}, "no skill directory in "},
	} {
		t.Run(name, func(t *testing.T) {
			dir, out := t.TempDir(), t.TempDir()
			for p, text := range c.files {
				write(t, filepath.Join(dir, p), text)
			}
			var stdout, stderr bytes.Buffer
			if code := run([]string{dir, out}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), c.want) {
				t.Errorf("exit %d: %s", code, stderr.String())
			}
			if _, err := os.Stat(filepath.Join(out, "manifest.json")); err == nil {
				t.Error("a manifest was written")
			}
		})
	}
	var stderr bytes.Buffer
	if code := run(nil, &stderr, &stderr); code != 2 {
		t.Errorf("no arguments: exit %d", code)
	}
}
