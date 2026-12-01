package skills

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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

// bucket serves bundles over HTTP, as a caller's bucket would, and counts
// the requests it gets.
type bucket struct {
	dir, url string
	gets     atomic.Int32
}

func newBucket(t *testing.T) *bucket {
	t.Helper()
	b := &bucket{dir: t.TempDir()}
	files := http.FileServer(http.Dir(b.dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.gets.Add(1)
		files.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	b.url = srv.URL
	return b
}

// put stores a bundle under its digest and returns a ref to it as the
// skill docx.
func (b *bucket) put(digest string, data []byte) Ref {
	sum := strings.TrimPrefix(digest, "sha256:")
	_ = os.WriteFile(filepath.Join(b.dir, sum+".tar.zst"), data, 0o644)
	return Ref{Name: "docx", Digest: digest, URL: b.url + "/" + sum + ".tar.zst?X-Amz-Signature=secret"}
}

// store returns a store that fetches from b.
func (b *bucket) store(t *testing.T) *Store {
	t.Helper()
	return &Store{Cache: t.TempDir(), Origins: []string{b.url}}
}

// makeBundle packs dir into b and returns a ref to it as the skill docx.
func makeBundle(t *testing.T, b *bucket, dir string) Ref {
	t.Helper()
	var buf bytes.Buffer
	digest, err := Bundle(dir, &buf)
	if err != nil {
		t.Fatal(err)
	}
	return b.put(digest, buf.Bytes())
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
	b := newBucket(t)
	ref := makeBundle(t, b, write(t, t.TempDir(), map[string]string{"SKILL.md": docx, "scripts/make.py": "print(1)\n"}))
	s := b.store(t)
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
	// Once cached, the bundle is not fetched again, whatever the URL.
	gets := b.gets.Load()
	ref.URL = b.url + "/gone.tar.zst"
	if _, err := s.Open(context.Background(), ref); err != nil || b.gets.Load() != gets {
		t.Fatalf("%v, %d fetches", err, b.gets.Load()-gets)
	}
	if _, err := s.Open(context.Background(), Ref{Name: "pdf", Digest: ref.Digest, URL: ref.URL}); err == nil || !strings.Contains(err.Error(), `names it "docx"`) {
		t.Fatalf("other name: %v", err)
	}
}

// A bundle that contains the skill's directory itself, as
// `tar -C parent name` produces.
func TestTopLevelDir(t *testing.T) {
	b := newBucket(t)
	parent := t.TempDir()
	write(t, parent, map[string]string{"docx/SKILL.md": docx})
	var buf bytes.Buffer
	digest, err := bundleDir(parent, &buf)
	if err != nil {
		t.Fatal(err)
	}
	s := b.store(t)
	sk, err := s.Open(context.Background(), b.put(digest, buf.Bytes()))
	if err != nil || filepath.Base(sk.Dir) != strings.TrimPrefix(digest, "sha256:") {
		t.Fatalf("%+v %v", sk, err)
	}
}

func TestBadBundles(t *testing.T) {
	b := newBucket(t)
	ref := makeBundle(t, b, write(t, t.TempDir(), map[string]string{"SKILL.md": docx}))
	// A bundle whose bytes do not match its digest.
	sum := strings.TrimPrefix(ref.Digest, "sha256:")
	data, _ := os.ReadFile(filepath.Join(b.dir, sum+".tar.zst"))
	other := strings.Repeat("a", 64)
	s := b.store(t)
	if _, err := s.Open(context.Background(), b.put("sha256:"+other, data)); err == nil || !strings.Contains(err.Error(), "not the digest") {
		t.Fatalf("wrong hash: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.Cache, other)); err == nil {
		t.Fatal("a bundle with the wrong hash was cached")
	}
	// A missing bundle fails, and the error does not show the URL's
	// query, where a presigned URL keeps its signature.
	missing := Ref{Name: "docx", Digest: "sha256:" + strings.Repeat("b", 64), URL: b.url + "/missing.tar.zst?X-Amz-Signature=secret"}
	if _, err := s.Open(context.Background(), missing); err == nil || !strings.Contains(err.Error(), "404") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("missing bundle: %v", err)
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
		if _, err := s.Open(context.Background(), b.put(digest, buf.Bytes())); err == nil {
			t.Errorf("SKILL.md linked to %s opened", target)
		}
	}
}

func TestCheck(t *testing.T) {
	s := &Store{Origins: []string{"https://s3.example.com", "http://minio.storage.svc:9000/"}}
	good := Ref{Name: "docx", Digest: "sha256:" + strings.Repeat("a", 64), URL: "https://s3.example.com/skills/a.tar.zst?X-Amz-Signature=x"}
	if p := s.Check(good); p != "" {
		t.Fatal(p)
	}
	if p := s.Check(Ref{Name: good.Name, Digest: good.Digest, URL: "http://MINIO.storage.svc:9000/a"}); p != "" {
		t.Fatal(p)
	}
	for _, r := range []Ref{
		{"Docx", good.Digest, good.URL},
		{"a--b", good.Digest, good.URL},
		{"docx", "sha256:xyz", good.URL},
		{"docx", strings.Repeat("a", 64), good.URL},
		{"docx", good.Digest, ""},
		{"docx", good.Digest, "http://s3.example.com/a"},          // another scheme
		{"docx", good.Digest, "https://s3.example.com:8443/a"},    // another port
		{"docx", good.Digest, "https://evil.example/a"},           // another host
		{"docx", good.Digest, "https://u:p@s3.example.com/a"},     // a user
		{"docx", good.Digest, "file:///etc/passwd"},               // not http
		{"docx", good.Digest, "https://s3.example.com.evil.io/a"}, // a host that only starts the same
	} {
		if s.Check(r) == "" {
			t.Errorf("ref %+v passed", r)
		}
	}
	if (&Store{}).Check(good) == "" {
		t.Error("a store with no origins took a ref")
	}
}

// A redirect is not followed: it could lead to an origin that is not
// allowed.
func TestNoRedirect(t *testing.T) {
	b := newBucket(t)
	ref := makeBundle(t, b, write(t, t.TempDir(), map[string]string{"SKILL.md": docx}))
	redirect := httptest.NewServer(http.RedirectHandler(ref.URL, http.StatusFound))
	defer redirect.Close()
	s := &Store{Cache: t.TempDir(), Origins: []string{b.url, redirect.URL}}
	ref.URL = redirect.URL + "/x"
	if _, err := s.Open(context.Background(), ref); err == nil || !strings.Contains(err.Error(), "302") {
		t.Fatalf("redirect: %v", err)
	}
}

// Prune removes what no turn opened for maxAge, and what a fetch left.
func TestPrune(t *testing.T) {
	b := newBucket(t)
	old := makeBundle(t, b, write(t, t.TempDir(), map[string]string{"SKILL.md": docx}))
	used := makeBundle(t, b, write(t, t.TempDir(), map[string]string{"SKILL.md": docx, "v2": "x"}))
	s := b.store(t)
	for _, r := range []Ref{old, used} {
		if _, err := s.Open(context.Background(), r); err != nil {
			t.Fatal(err)
		}
	}
	long := time.Now().Add(-48 * time.Hour)
	leftover := filepath.Join(s.Cache, strings.Repeat("c", 64)+".unpack-1")
	os.Mkdir(leftover, 0o555) // read-only, as a bundle's directory may be
	for _, p := range []string{filepath.Join(s.Cache, strings.TrimPrefix(old.Digest, "sha256:")), filepath.Join(s.Cache, strings.TrimPrefix(used.Digest, "sha256:")), leftover} {
		os.Chtimes(p, long, long)
	}
	if _, err := s.Open(context.Background(), used); err != nil { // touches it
		t.Fatal(err)
	}
	if err := s.Prune(24 * time.Hour); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(s.Cache)
	if len(entries) != 1 || entries[0].Name() != strings.TrimPrefix(used.Digest, "sha256:") {
		t.Fatalf("left %v", entries)
	}
	// A pruned skill is fetched again.
	if _, err := s.Open(context.Background(), old); err != nil {
		t.Fatal(err)
	}
}

// The same files give the same digest, whatever their times and modes
// apart from the executable bit.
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

// A bundle that exceeds the store's limits when unpacked fails and is not
// cached.
func TestLimits(t *testing.T) {
	b := newBucket(t)
	ref := makeBundle(t, b, write(t, t.TempDir(), map[string]string{"SKILL.md": docx, "zeros": strings.Repeat("\x00", 2<<20), "a": "1", "b": "2"}))
	if info, _ := os.Stat(filepath.Join(b.dir, strings.TrimPrefix(ref.Digest, "sha256:")+".tar.zst")); info.Size() > 4<<10 {
		t.Fatalf("bundle is %d bytes; want a small one that unpacks large", info.Size())
	}
	for what, s := range map[string]*Store{
		"files":   {MaxUnpacked: 1 << 20},
		"entries": {MaxEntries: 3},
		"bundle":  {MaxSize: 100},
	} {
		s.Origins, s.Cache = []string{b.url}, t.TempDir()
		_, err := s.Open(context.Background(), ref)
		if err == nil {
			t.Errorf("%s: opened", what)
		}
		if entries, _ := os.ReadDir(s.Cache); len(entries) != 0 {
			t.Errorf("%s: left %v in the cache", what, entries)
		}
	}
	s := &Store{Origins: []string{b.url}, Cache: t.TempDir(), MaxUnpacked: 3 << 20, MaxEntries: 4}
	if _, err := s.Open(context.Background(), ref); err != nil {
		t.Fatalf("within the limits: %v", err)
	}
}
