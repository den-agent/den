package skills

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/den-agent/harness/workspace"
)

// bundleDir packs dir as it is, without checking it, and returns its
// digest.
func bundleDir(dir string, w io.Writer) (string, error) {
	h := sha256.New()
	err := workspace.Pack(dir, io.MultiWriter(w, h), 1<<20)
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), err
}

// write creates files under root to make a skill directory.
func write(t *testing.T, root string, files map[string]string) string {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// makeBundle packs dir into the bundle directory bundles and returns its ref.
func makeBundle(t *testing.T, bundles, name, dir string) Ref {
	t.Helper()
	var buf bytes.Buffer
	digest, err := Bundle(dir, &buf)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(bundles, strings.TrimPrefix(digest, "sha256:")+".tar.zst"), buf.Bytes(), 0o644)
	return Ref{Name: name, Digest: digest}
}

const docx = `---
name: docx
description: >
  Create and edit Word documents.
  Use when the user mentions .docx.
license: Proprietary
metadata:
  den-requires: python3 shopnexus
  version: 1.0
---
# docx

Run scripts/make.py.
`

func TestOpen(t *testing.T) {
	bundles := t.TempDir()
	ref := makeBundle(t, bundles, "docx", write(t, t.TempDir(), map[string]string{"SKILL.md": docx, "scripts/make.py": "print(1)\n"}))
	s := &Store{Fetch: Dir(bundles), Cache: t.TempDir()}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			sk, err := s.Open(context.Background(), ref)
			if err != nil {
				t.Error(err)
				return
			}
			if sk.Description != "Create and edit Word documents. Use when the user mentions .docx." || strings.Join(sk.Requires(), ",") != "python3,shopnexus" || sk.Metadata["version"] != "1.0" {
				t.Errorf("skill %+v", sk)
			}
			if data, err := os.ReadFile(filepath.Join(sk.Dir, "scripts", "make.py")); err != nil || string(data) != "print(1)\n" {
				t.Errorf("script %q %v", data, err)
			}
		})
	}
	wg.Wait()
	// Once cached, the bundle is not fetched again.
	s.Fetch = func(context.Context, string) (r io.ReadCloser, err error) { t.Fatal("fetched again"); return r, err }
	if _, err := s.Open(context.Background(), ref); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(context.Background(), Ref{Name: "pdf", Digest: ref.Digest}); err == nil || !strings.Contains(err.Error(), `names it "docx"`) {
		t.Fatalf("other name: %v", err)
	}
}

// A bundle that contains the skill's directory itself, as
// `tar -C parent name` produces.
func TestTopLevelDir(t *testing.T) {
	bundles := t.TempDir()
	parent := t.TempDir()
	write(t, parent, map[string]string{"docx/SKILL.md": docx})
	var buf bytes.Buffer
	digest, err := bundleDir(parent, &buf)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(bundles, strings.TrimPrefix(digest, "sha256:")+".tar.zst"), buf.Bytes(), 0o644)
	s := &Store{Fetch: Dir(bundles), Cache: t.TempDir()}
	sk, err := s.Open(context.Background(), Ref{Name: "docx", Digest: digest})
	if err != nil || filepath.Base(sk.Dir) != strings.TrimPrefix(digest, "sha256:") {
		t.Fatalf("%+v %v", sk, err)
	}
}

func TestBadBundles(t *testing.T) {
	bundles := t.TempDir()
	ref := makeBundle(t, bundles, "docx", write(t, t.TempDir(), map[string]string{"SKILL.md": docx}))
	// A bundle whose bytes do not match its digest.
	sum := strings.TrimPrefix(ref.Digest, "sha256:")
	data, _ := os.ReadFile(filepath.Join(bundles, sum+".tar.zst"))
	other := strings.Repeat("a", 64)
	os.WriteFile(filepath.Join(bundles, other+".tar.zst"), data, 0o644)
	s := &Store{Fetch: Dir(bundles), Cache: t.TempDir()}
	if _, err := s.Open(context.Background(), Ref{Name: "docx", Digest: "sha256:" + other}); err == nil || !strings.Contains(err.Error(), "not the digest") {
		t.Fatalf("wrong hash: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.Cache, other)); err == nil {
		t.Fatal("a bundle with the wrong hash was cached")
	}
	if _, err := s.Open(context.Background(), Ref{Name: "docx", Digest: "sha256:" + strings.Repeat("b", 64)}); err == nil {
		t.Fatal("a missing bundle opened")
	}
	// A SKILL.md that links outside the bundle is not read: the runtime
	// would read a host file, and a link to /dev/zero would never end.
	for _, target := range []string{write(t, t.TempDir(), map[string]string{"x.md": docx}) + "/x.md", "/dev/zero"} {
		dir := t.TempDir()
		os.Symlink(target, filepath.Join(dir, "SKILL.md"))
		var buf bytes.Buffer
		digest, err := bundleDir(dir, &buf)
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(bundles, strings.TrimPrefix(digest, "sha256:")+".tar.zst"), buf.Bytes(), 0o644)
		if _, err := s.Open(context.Background(), Ref{Name: "docx", Digest: digest}); err == nil {
			t.Errorf("SKILL.md linked to %s opened", target)
		}
	}
	for _, r := range []Ref{{"Docx", ref.Digest}, {"a--b", ref.Digest}, {"docx", "sha256:xyz"}, {"docx", sum}} {
		if CheckRef(r) == "" {
			t.Errorf("ref %+v passed", r)
		}
	}
}

func TestRead(t *testing.T) {
	cases := map[string]string{
		"no frontmatter":   "# docx\n",
		"no closing line":  "---\nname: docx\ndescription: x\n",
		"no description":   "---\nname: docx\n---\n",
		"bad name":         "---\nname: Docx\ndescription: x\n---\n",
		"long description": "---\nname: docx\ndescription: " + strings.Repeat("x", 1025) + "\n---\n",
		"bad yaml":         "---\nname: [docx\ndescription: x\n---\n",
	}
	for what, content := range cases {
		dir := write(t, t.TempDir(), map[string]string{"SKILL.md": content})
		if _, err := Read(dir); err == nil {
			t.Errorf("%s: read", what)
		}
	}
	dir := write(t, t.TempDir(), map[string]string{"SKILL.md": "---\r\nname: x\r\ndescription: y\r\nallowed-tools: Bash(git:*)\r\n---"})
	if sk, err := Read(dir); err != nil || sk.Name != "x" || sk.Description != "y" {
		t.Fatalf("CRLF and no body: %+v %v", sk, err)
	}
}

// A bundle that exceeds the store's limits when unpacked fails and is not
// cached.
func TestLimits(t *testing.T) {
	bundles := t.TempDir()
	ref := makeBundle(t, bundles, "docx", write(t, t.TempDir(), map[string]string{"SKILL.md": docx, "zeros": strings.Repeat("\x00", 2<<20), "a": "1", "b": "2"}))
	if info, _ := os.Stat(filepath.Join(bundles, strings.TrimPrefix(ref.Digest, "sha256:")+".tar.zst")); info.Size() > 4<<10 {
		t.Fatalf("bundle is %d bytes; want a small one that unpacks large", info.Size())
	}
	for what, s := range map[string]*Store{
		"files":   {MaxUnpacked: 1 << 20},
		"entries": {MaxEntries: 3},
		"bundle":  {MaxSize: 100},
	} {
		s.Fetch, s.Cache = Dir(bundles), t.TempDir()
		_, err := s.Open(context.Background(), ref)
		if err == nil {
			t.Errorf("%s: opened", what)
		}
		if entries, _ := os.ReadDir(s.Cache); len(entries) != 0 {
			t.Errorf("%s: left %v in the cache", what, entries)
		}
	}
	s := &Store{Fetch: Dir(bundles), Cache: t.TempDir(), MaxUnpacked: 3 << 20, MaxEntries: 4}
	if _, err := s.Open(context.Background(), ref); err != nil {
		t.Fatalf("within the limits: %v", err)
	}
}
