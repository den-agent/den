package skills

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/den-agent/harness/api"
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

// pack packs dir with Bundle and returns the skill docx with its digest,
// and the bundle.
func pack(t *testing.T, dir string) (ref api.Skill, bundle []byte) {
	t.Helper()
	var buf bytes.Buffer
	digest, err := Bundle(dir, &buf)
	if err != nil {
		t.Fatal(err)
	}
	return api.Skill{Name: "docx", Digest: digest}, buf.Bytes()
}

// put packs dir into s and returns the skill docx.
func put(t *testing.T, s *Store, dir string) api.Skill {
	t.Helper()
	ref, data := pack(t, dir)
	if err := s.Put(t.Context(), ref.Digest, bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	return ref
}

const docx = `---
name: docx
description: >
  Create and edit Word documents.
  Use when the user mentions .docx.
license: Proprietary
metadata:
  requires: python3 shopnexus
  version: 1.0
---
# docx

Run scripts/make.py.
`

// F-SKILL-04 A1, A2.
// F-SKILL-02 E6.
func TestOpen(t *testing.T) {
	s := &Store{Cache: t.TempDir()}
	ref, data := pack(t, write(t, t.TempDir(), map[string]string{"SKILL.md": docx, "scripts/make.py": "print(1)\n"}))
	if _, err := s.Open(ref); !errors.Is(err, ErrMissing) || s.Has(ref.Digest) {
		t.Fatalf("before the upload: %v", err)
	}
	// Two uploads of the same bundle at once are fine.
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := s.Put(t.Context(), ref.Digest, bytes.NewReader(data)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if !s.Has(ref.Digest) {
		t.Fatal("not kept")
	}
	for range 4 {
		wg.Go(func() {
			sk, err := s.Open(ref)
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
	if _, err := s.Open(api.Skill{Name: "pdf", Digest: ref.Digest}); err == nil || !strings.Contains(err.Error(), `names it "docx"`) {
		t.Fatalf("other name: %v", err)
	}
	// In a group, SKILL.md gives the name without the group, and the
	// skill keeps the turn's name.
	if sk, err := s.Open(api.Skill{Name: "office:docx", Digest: ref.Digest}); err != nil || sk.Name != "office:docx" {
		t.Fatalf("in a group: %+v %v", sk, err)
	}
	if _, err := s.Open(api.Skill{Name: "docx:pdf", Digest: ref.Digest}); err == nil || !strings.Contains(err.Error(), `names it "docx"`) {
		t.Fatalf("other name in a group: %v", err)
	}
}

// A bundle that contains the skill's directory itself, as
// `tar -C parent name` produces.
// F-SKILL-04 4.
func TestTopLevelDir(t *testing.T) {
	parent := t.TempDir()
	write(t, parent, map[string]string{"docx/SKILL.md": docx})
	var buf bytes.Buffer
	digest, err := bundleDir(parent, &buf)
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{Cache: t.TempDir()}
	if err = s.Put(t.Context(), digest, &buf); err != nil {
		t.Fatal(err)
	}
	sk, err := s.Open(api.Skill{Name: "docx", Digest: digest})
	if err != nil || filepath.Base(sk.Dir) != strings.TrimPrefix(digest, "sha256:") {
		t.Fatalf("%+v %v", sk, err)
	}
}

// F-SKILL-04 E2, E4.
func TestBadBundles(t *testing.T) {
	s := &Store{Cache: t.TempDir()}
	_, data := pack(t, write(t, t.TempDir(), map[string]string{"SKILL.md": docx}))
	// A bundle whose bytes do not match its digest.
	other := strings.Repeat("a", 64)
	if err := s.Put(t.Context(), "sha256:"+other, bytes.NewReader(data)); err == nil || !strings.Contains(err.Error(), "not the digest") {
		t.Fatalf("wrong hash: %v", err)
	}
	if entries, _ := os.ReadDir(s.Cache); len(entries) != 0 {
		t.Fatalf("a bundle with the wrong hash left %v", entries)
	}
	if err := s.Put(t.Context(), "md5:x", bytes.NewReader(data)); err == nil {
		t.Fatal("a bad digest was taken")
	}
	// A bundle without a valid SKILL.md is refused.
	var badData bytes.Buffer
	bad, err := bundleDir(write(t, t.TempDir(), map[string]string{"SKILL.md": "# docx\n"}), &badData)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put(t.Context(), bad, &badData); err == nil || s.Has(bad) {
		t.Fatalf("no frontmatter: %v", err)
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
		if err := s.Put(t.Context(), digest, &buf); err == nil {
			t.Errorf("SKILL.md linked to %s taken", target)
		}
	}
}

// F-SKILL-01 E3.
func TestCheck(t *testing.T) {
	good := api.Skill{Name: "docx", Digest: "sha256:" + strings.Repeat("a", 64), When: "Use for Word documents."}
	for _, name := range []string{"docx", "office:docx", "my-plugin:word-docs", strings.Repeat("a", 64) + ":" + strings.Repeat("b", 64)} {
		if p := Check(api.Skill{Name: name, Digest: good.Digest, When: good.When, Requires: []string{"pandoc", "/opt/x/bin/y"}}); p != "" {
			t.Errorf("%s: %s", name, p)
		}
	}
	for _, r := range []api.Skill{
		{Name: "Docx", Digest: good.Digest, When: good.When},
		{Name: "a--b", Digest: good.Digest, When: good.When},
		{Name: ":docx", Digest: good.Digest, When: good.When},
		{Name: "office:", Digest: good.Digest, When: good.When},
		{Name: "a:b:c", Digest: good.Digest, When: good.When},
		{Name: "office/docx", Digest: good.Digest, When: good.When},
		{Name: strings.Repeat("a", 65) + ":b", Digest: good.Digest, When: good.When},
		{Name: "docx", Digest: "sha256:xyz", When: good.When},
		{Name: "docx", Digest: strings.Repeat("a", 64), When: good.When},
		{Name: "docx", Digest: good.Digest},
		{Name: "docx", Digest: good.Digest, When: " \n "},
		{Name: "docx", Digest: good.Digest, When: strings.Repeat("a", 1025)},
		{Name: "docx", Digest: good.Digest, When: good.When, Requires: []string{""}},
		{Name: "docx", Digest: good.Digest, When: good.When, Requires: []string{"pandoc soffice"}},
	} {
		if Check(r) == "" {
			t.Errorf("ref %+v passed", r)
		}
	}
}

// Ref is what a caller keeps of a bundle it imports: its name, its When
// and its Requires, which a turn sends with the digest.
// F-SKILL-06 3.
func TestRef(t *testing.T) {
	sk, err := Read(write(t, t.TempDir(), map[string]string{"SKILL.md": "---\nname: docx\ndescription: Word.\nmetadata:\n  when: Use for Word.\n  requires: pandoc soffice\n---\n"}))
	if err != nil {
		t.Fatal(err)
	}
	got := sk.Ref("sha256:" + strings.Repeat("a", 64))
	if got.Name != "docx" || got.When != "Use for Word." || strings.Join(got.Requires, " ") != "pandoc soffice" || Check(got) != "" {
		t.Fatalf("%+v", got)
	}
}

// A URL must be at one of the store's origins, and a store with none
// takes no URL.
// F-SKILL-02 E4.
func TestCheckURL(t *testing.T) {
	s := &Store{Origins: []string{"https://bucket.s3.example.com", "http://minio:9000/"}}
	for _, u := range []string{"https://bucket.s3.example.com/docx.tar.zst?X-Amz-Signature=x", "HTTPS://Bucket.S3.example.com/x", "http://minio:9000/x"} {
		if p := s.CheckURL(u); p != "" {
			t.Errorf("%s: %s", u, p)
		}
	}
	for _, u := range []string{"https://other.example.com/x", "http://bucket.s3.example.com/x", "http://minio/x", "https://user@bucket.s3.example.com/x", "file:///etc/passwd", "/x"} {
		if s.CheckURL(u) == "" {
			t.Errorf("%s passed", u)
		}
	}
	if p := (&Store{}).CheckURL("https://bucket.s3.example.com/x"); !strings.Contains(p, "no origin") {
		t.Errorf("no origins: %q", p)
	}
}

// Fetch keeps a bundle as Put does. It follows no redirect, and its
// errors leave out the URL's query.
// F-SKILL-02 5, E5.
func TestFetch(t *testing.T) {
	ref, data := pack(t, write(t, t.TempDir(), map[string]string{"SKILL.md": docx}))
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/docx":
			w.Write(data)
		case "/moved":
			http.Redirect(w, r, "/docx", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer hs.Close()
	s := &Store{Cache: t.TempDir(), Origins: []string{hs.URL}}
	for path, want := range map[string]string{
		"/moved?X-Amz-Signature=secret": "302 Found",
		"/gone?X-Amz-Signature=secret":  "404 Not Found",
	} {
		err := s.Fetch(t.Context(), api.Skill{Name: "docx", Digest: ref.Digest}, hs.URL+path)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "secret") || s.Has(ref.Digest) {
			t.Errorf("%s: %v", path, err)
		}
	}
	other := api.Skill{Name: "docx", Digest: "sha256:" + strings.Repeat("a", 64)}
	if err := s.Fetch(t.Context(), other, hs.URL+"/docx"); err == nil || !strings.Contains(err.Error(), "not the digest") {
		t.Errorf("wrong hash: %v", err)
	}
	if err := s.Fetch(t.Context(), ref, hs.URL+"/docx?X-Amz-Signature=secret"); err != nil {
		t.Fatal(err)
	}
	if sk, err := s.Open(ref); err != nil || sk.Name != "docx" {
		t.Fatalf("%+v %v", sk, err)
	}
}

// A bundle that takes the cache over MaxTotal removes the ones used
// longest ago, never itself.
// F-SKILL-04 6.
// F-SKILL-05 1, E1.
func TestCacheLimit(t *testing.T) {
	s := &Store{Cache: t.TempDir(), MaxTotal: 10 << 10}
	bundle := func(n string) api.Skill {
		return put(t, s, write(t, t.TempDir(), map[string]string{"SKILL.md": docx, "data": strings.Repeat(n, 4000)}))
	}
	a, b := bundle("a"), bundle("b")
	if _, err := s.Open(a); err != nil { // a is now used after b
		t.Fatal(err)
	}
	c := bundle("c")
	if !s.Has(a.Digest) || s.Has(b.Digest) || !s.Has(c.Digest) {
		t.Fatalf("after c: a %v, b %v, c %v", s.Has(a.Digest), s.Has(b.Digest), s.Has(c.Digest))
	}
	if err := (&Store{MaxTotal: 1 << 30}).CheckLimits(); err == nil {
		t.Fatal("a 1GB bundle passed in a 1GB cache")
	}
	if err := (&Store{}).CheckLimits(); err != nil {
		t.Fatal(err)
	}
}

// A cache that cannot be measured or pruned does not fail the fetch that
// went over its cap: the bundle just kept is used.
// F-SKILL-04 A3.
func TestCacheLimitFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads any directory")
	}
	s := &Store{Cache: t.TempDir(), MaxTotal: 1}
	locked := filepath.Join(s.Cache, strings.Repeat("ab", 32), "locked")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	ref := put(t, s, write(t, t.TempDir(), map[string]string{"SKILL.md": docx}))
	if _, err := s.Open(ref); err != nil {
		t.Fatal(err)
	}
}

// Place puts a skill's files in a turn's directory, at its path, linked
// to the cache's: they stay when the cache removes the bundle. Placing it
// again changes nothing.
// F-SKILL-02 8.
func TestPlace(t *testing.T) {
	s := &Store{Cache: t.TempDir()}
	ref := put(t, s, write(t, t.TempDir(), map[string]string{"SKILL.md": docx, "scripts/make.py": "print(1)\n"}))
	if err := os.Symlink("make.py", filepath.Join(s.Cache, strings.TrimPrefix(ref.Digest, "sha256:"), "scripts", "link.py")); err != nil {
		t.Fatal(err)
	}
	sk, err := s.Open(ref)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := s.TurnDir()
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if perr := Place(sk, dir, "office/docx"); perr != nil {
			t.Fatal(perr)
		}
	}
	placed := filepath.Join(dir, "office", "docx")
	src, _ := os.Stat(filepath.Join(sk.Dir, "scripts", "make.py"))
	got, err := os.Stat(filepath.Join(placed, "scripts", "make.py"))
	if err != nil || !os.SameFile(src, got) || got.Mode().Perm()&0o100 == 0 {
		t.Fatalf("make.py: %v %v", got, err)
	}
	if target, lerr := os.Readlink(filepath.Join(placed, "scripts", "link.py")); lerr != nil || target != "make.py" {
		t.Fatalf("link: %q %v", target, lerr)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 || entries[0].Name() != "office" {
		t.Fatalf("turn's directory: %v", entries)
	}
	s.mu.Lock()
	err = s.remove(strings.TrimPrefix(ref.Digest, "sha256:"))
	s.mu.Unlock()
	if data, rerr := os.ReadFile(filepath.Join(placed, "SKILL.md")); err != nil || rerr != nil || string(data) != docx {
		t.Fatalf("after removal: %v %v", err, rerr)
	}
}

// Sweep removes what unfinished fetches, removals and turns left, and
// keeps the bundles.
// F-SKILL-05 2.
func TestSweep(t *testing.T) {
	s := &Store{Cache: t.TempDir()}
	kept := put(t, s, write(t, t.TempDir(), map[string]string{"SKILL.md": docx}))
	if _, err := s.TurnDir(); err != nil {
		t.Fatal(err)
	}
	unpack := filepath.Join(s.Cache, strings.Repeat("c", 64)+".unpack-1")
	os.Mkdir(unpack, 0o555) // read-only, as a bundle's directory may be
	os.WriteFile(filepath.Join(s.Cache, "bundle.put-1"), []byte("x"), 0o644)
	os.Mkdir(filepath.Join(s.Cache, strings.Repeat("d", 64)+".prune-1"), 0o755)
	if err := s.Sweep(); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(s.Cache)
	if len(entries) != 1 || entries[0].Name() != strings.TrimPrefix(kept.Digest, "sha256:") {
		t.Fatalf("left %v", entries)
	}
	if _, err := s.Open(kept); err != nil {
		t.Fatal(err)
	}
}

// Sweep creates a missing cache, and stops the runtime when it cannot
// write there, as when the image's user does not own the directory.
// F-SKILL-05 E2, E3.
func TestSweepNeedsAWritableCache(t *testing.T) {
	s := &Store{Cache: filepath.Join(t.TempDir(), "a", "skills")}
	if err := s.Sweep(); err != nil || !isDir(s.Cache) {
		t.Fatalf("missing cache: %v", err)
	}
	if entries, _ := os.ReadDir(s.Cache); len(entries) != 0 {
		t.Fatalf("left %v", entries)
	}
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	parent := t.TempDir()
	os.Chmod(parent, 0o555)
	t.Cleanup(func() { os.Chmod(parent, 0o755) })
	if err := (&Store{Cache: filepath.Join(parent, "skills")}).Sweep(); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("read-only parent: %v", err)
	}
	ro := filepath.Join(t.TempDir(), "skills")
	os.Mkdir(ro, 0o555)
	t.Cleanup(func() { os.Chmod(ro, 0o755) })
	if err := (&Store{Cache: ro}).Sweep(); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("read-only cache: %v", err)
	}
}

// The same files give the same digest, whatever their times and modes
// apart from the executable bit.
// F-SKILL-06 2.
func TestBundleIsStable(t *testing.T) {
	files := map[string]string{"SKILL.md": docx, "scripts/make.py": "print(1)\n"}
	digest := func(dir string) string {
		var buf bytes.Buffer
		d, err := Bundle(dir, &buf)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	a := write(t, t.TempDir(), files)
	b := write(t, t.TempDir(), files)
	long := time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(b, "SKILL.md"), long, long)
	os.Chmod(filepath.Join(b, "SKILL.md"), 0o664)
	os.Chmod(filepath.Join(a, "scripts", "make.py"), 0o755)
	os.Chmod(filepath.Join(b, "scripts", "make.py"), 0o775)
	os.Chmod(filepath.Join(a, "SKILL.md"), 0o644)
	if digest(a) != digest(b) {
		t.Fatal("the same files gave two digests")
	}
	os.Chmod(filepath.Join(b, "scripts", "make.py"), 0o644)
	if digest(a) == digest(b) {
		t.Fatal("a script that is no longer executable gave the same digest")
	}
}

// F-SKILL-06 E1.
func TestRead(t *testing.T) {
	cases := map[string]string{
		"no frontmatter":   "# docx\n",
		"no closing line":  "---\nname: docx\ndescription: x\n",
		"no description":   "---\nname: docx\n---\n",
		"bad name":         "---\nname: Docx\ndescription: x\n---\n",
		"long description": "---\nname: docx\ndescription: " + strings.Repeat("x", 1025) + "\n---\n",
		"bad yaml":         "---\nname: [docx\ndescription: x\n---\n",
		"long when":        "---\nname: docx\ndescription: x\nmetadata:\n  when: " + strings.Repeat("x", 201) + "\n---\n",
	}
	for what, content := range cases {
		dir := write(t, t.TempDir(), map[string]string{"SKILL.md": content})
		if _, err := Read(dir); err == nil {
			t.Errorf("%s: read", what)
		}
	}
	dir := write(t, t.TempDir(), map[string]string{"SKILL.md": "---\r\nname: x\r\ndescription: y\r\nallowed-tools: Bash(git:*)\r\n---"})
	if sk, err := Read(dir); err != nil || sk.Name != "x" || sk.Description != "y" || sk.When() != "y" {
		t.Fatalf("CRLF and no body: %+v %v", sk, err)
	}
	dir = write(t, t.TempDir(), map[string]string{"SKILL.md": "---\nname: x\ndescription: Does x.\nmetadata:\n  when: >\n    Use when\n    asked for x.\n---\n"})
	if sk, err := Read(dir); err != nil || sk.When() != "Use when asked for x." {
		t.Fatalf("when: %q %v", sk.When(), err)
	}
}

// A bundle that exceeds the store's limits is refused and not kept.
// F-SKILL-04 E1, E3.
func TestLimits(t *testing.T) {
	ref, data := pack(t, write(t, t.TempDir(), map[string]string{"SKILL.md": docx, "zeros": strings.Repeat("\x00", 2<<20), "a": "1", "b": "2"}))
	if len(data) > 4<<10 {
		t.Fatalf("bundle is %d bytes; want a small one that unpacks large", len(data))
	}
	for what, s := range map[string]*Store{
		"files":   {MaxUnpacked: 1 << 20},
		"entries": {MaxEntries: 3},
		"bundle":  {MaxSize: 100},
	} {
		s.Cache = t.TempDir()
		err := s.Put(t.Context(), ref.Digest, bytes.NewReader(data))
		if err == nil {
			t.Errorf("%s: taken", what)
		}
		if what == "bundle" && !errors.Is(err, ErrTooLarge) {
			t.Errorf("bundle: %v", err)
		}
		if entries, _ := os.ReadDir(s.Cache); len(entries) != 0 {
			t.Errorf("%s: left %v in the cache", what, entries)
		}
	}
	s := &Store{Cache: t.TempDir(), MaxUnpacked: 3 << 20, MaxEntries: 4}
	if err := s.Put(t.Context(), ref.Digest, bytes.NewReader(data)); err != nil {
		t.Fatalf("within the limits: %v", err)
	}
}
