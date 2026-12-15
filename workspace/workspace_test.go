package workspace

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

func files(t *testing.T, dir string, fs map[string]string) {
	t.Helper()
	for name, content := range fs {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if strings.HasPrefix(content, "->") {
			if err := os.Symlink(content[2:], p); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func list(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, _ error) error {
		rel, _ := filepath.Rel(dir, p)
		switch {
		case rel == ".":
		case info.Mode()&os.ModeSymlink != 0:
			link, _ := os.Readlink(p)
			out = append(out, rel+"->"+link)
		case info.IsDir():
			out = append(out, rel+"/")
		default:
			data, _ := os.ReadFile(p)
			out = append(out, rel+"="+string(data))
		}
		return nil
	})
	return strings.Join(out, " ")
}

// F-WS-02 2, E2.
func TestPackExtract(t *testing.T) {
	src := t.TempDir()
	files(t, src, map[string]string{
		"main.go":                    "package main",
		"src/app.py":                 "print(1)",
		"src/__pycache__/app.pyc":    "x",
		".cache/go-build/aa":         "x",
		"web/node_modules/a/i.js":    "1",
		"web/node_modules/.cache/x":  "x",
		".agent/out/call_1.txt":      "long output",
		"link":                       "->main.go",
		"escape":                     "->/etc/passwd",
		"web/node_modules/.bin/tool": "->../a/i.js",
	})
	os.Chmod(filepath.Join(src, "main.go"), 0o755)
	var buf bytes.Buffer
	if err := Pack(src, &buf, 1<<20); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if err := Extract(&buf, dst, Limits{}); err != nil {
		t.Fatal(err)
	}
	want := ".agent/ .agent/out/ .agent/out/call_1.txt=long output escape->/etc/passwd link->main.go main.go=package main " +
		"src/ src/app.py=print(1) web/ web/node_modules/ web/node_modules/.bin/ web/node_modules/.bin/tool->../a/i.js web/node_modules/a/ web/node_modules/a/i.js=1"
	if got := list(t, dst); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if info, _ := os.Stat(filepath.Join(dst, "main.go")); info.Mode().Perm() != 0o755 {
		t.Errorf("mode %v", info.Mode())
	}

	if err := Pack(src, &bytes.Buffer{}, 10); !errors.Is(err, ErrTooLarge) {
		t.Errorf("over the limit: %v", err)
	}

	// Empty files hold no content, but their headers count. R-WS-05.
	empty := t.TempDir()
	for name := range strings.FieldsSeq("a b c d e f g h i j k l m n o p q r s t u") {
		if err := os.WriteFile(filepath.Join(empty, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := PackStable(empty, &bytes.Buffer{}, 10<<10); !errors.Is(err, ErrTooLarge) {
		t.Errorf("empty files over the limit: %v", err)
	}
}

// A tampered archive cannot write outside the directory.
// F-WS-01 E3.
func TestExtractStaysInside(t *testing.T) {
	for name, entries := range map[string][]tar.Header{
		"dotdot":       {{Name: "../x", Typeflag: tar.TypeReg}},
		"absolute":     {{Name: "/tmp/x", Typeflag: tar.TypeReg}},
		"through link": {{Name: "l", Typeflag: tar.TypeSymlink, Linkname: "/tmp"}, {Name: "l/x", Typeflag: tar.TypeReg}},
		"link dotdot":  {{Name: "l", Typeflag: tar.TypeSymlink, Linkname: "../.."}, {Name: "l/x", Typeflag: tar.TypeReg}},
	} {
		var buf bytes.Buffer
		zw, _ := zstd.NewWriter(&buf)
		tw := tar.NewWriter(zw)
		for _, h := range entries {
			h.Mode = 0o644
			tw.WriteHeader(&h)
		}
		tw.Close()
		zw.Close()
		parent := t.TempDir()
		dst := filepath.Join(parent, "a", "b")
		os.MkdirAll(dst, 0o755)
		if err := Extract(&buf, dst, Limits{}); err == nil {
			t.Errorf("%s: extracted", name)
		}
		if _, err := os.Stat(filepath.Join(parent, "x")); err == nil {
			t.Errorf("%s: wrote outside", name)
		}
	}
	if _, err := os.Stat("/tmp/x"); err == nil {
		t.Log("note: /tmp/x exists (not from this test?)")
	}
}

// bucket is a store of objects by path, as a caller's bucket answers
// presigned URLs: GET or 404, and PUT with its length.
type bucket struct {
	mu      sync.Mutex
	objects map[string][]byte
	gets    int
}

func newBucket(t *testing.T) (*bucket, *httptest.Server) {
	t.Helper()
	b := &bucket{objects: map[string][]byte{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		defer b.mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			b.gets++
			data, ok := b.objects[r.URL.Path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Write(data)
		case http.MethodPut:
			if r.ContentLength < 0 {
				http.Error(w, "no length", http.StatusLengthRequired)
				return
			}
			data, _ := io.ReadAll(r.Body)
			b.objects[r.URL.Path] = data
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)
	return b, srv
}

// A version put whose version file cannot be written is still saved; the
// local copy has no version, so the next turn downloads it.
// F-WS-02 A1.
func TestSaveVersionFileFails(t *testing.T) {
	_, srv := newBucket(t)
	ctx := context.Background()
	s := &Store{Cache: t.TempDir()}
	dir, _, err := s.Open(ctx, "conv-1", nil)
	if err != nil {
		t.Fatal(err)
	}
	files(t, dir, map[string]string{"a.txt": "one"})
	if err = os.Mkdir(s.version("conv-1"), 0o755); err != nil { // a file cannot be written there
		t.Fatal(err)
	}
	size, err := s.Save(ctx, "conv-1", Version{Name: "t1", URL: srv.URL + "/conv-1/t1?sig=x"})
	if err != nil || size == 0 {
		t.Fatalf("save: %d, %v", size, err)
	}
	if _, err := os.Stat(s.version("conv-1")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the version file is still there: %v", err)
	}
}

// F-WS-01, F-WS-01 A1, A2, A3, E1. F-WS-02, F-WS-02 E2, E4. F-WS-03. F-WS-05 3, 4, 5.
func TestStore(t *testing.T) {
	b, srv := newBucket(t)
	ctx := context.Background()
	v := func(name string) *Version { return &Version{Name: name, URL: srv.URL + "/conv-1/" + name + "?sig=x"} }
	s := &Store{Cache: t.TempDir()}

	// Each open stands for a turn, released at once: what the test writes
	// after it does not matter to Release.
	open := func(s *Store, from *Version, want, how string) string {
		t.Helper()
		dir, got, err := s.Open(ctx, "conv-1", from)
		if err != nil || got != how || list(t, dir) != want {
			t.Fatalf("open %v: %v, %s %q; want %s %q", from, err, got, list(t, dir), how, want)
		}
		if err = s.Release(ctx, "conv-1"); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	save := func(s *Store, to *Version) {
		t.Helper()
		if _, err := s.Save(ctx, "conv-1", *to); err != nil {
			t.Fatal(err)
		}
	}

	dir := open(s, nil, "", New)
	files(t, dir, map[string]string{"a.txt": "one", ".cache/x": "cache"})
	save(s, v("t1"))

	// Same pod, next turn from t1: the local copy is used, with its cache.
	gets := b.gets
	dir = open(s, v("t1"), ".cache/ .cache/x=cache a.txt=one", Local)
	if b.gets != gets {
		t.Fatal("fetched a version the local copy is")
	}
	files(t, dir, map[string]string{"a.txt": "two"})
	save(s, v("t2"))

	// Another pod: t2 is downloaded, without the cache.
	other := &Store{Cache: t.TempDir()}
	open(other, v("t2"), "a.txt=two", Download)
	// An edit from the first message: back to t1, which this pod's copy
	// (t2) is not.
	open(s, v("t1"), "a.txt=one", Download)
	// A version the caller deleted: empty.
	open(s, v("gone"), "", Missing)
	if _, _, err := s.Open(ctx, "../x", nil); err == nil {
		t.Fatal("bad id accepted")
	}

	// A turn not saved, or whose Save failed, leaves its changes in the
	// local copy; the next turn gets the version it names, not them.
	dir = open(s, v("t1"), "a.txt=one", Download)
	files(t, dir, map[string]string{"a.txt": "unsaved"})
	small := &Store{Cache: s.Cache, MaxSize: 1}
	if _, err := small.Save(ctx, "conv-1", *v("t3")); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("save over the limit: %v", err)
	}
	if _, ok := b.objects["/conv-1/t3"]; ok {
		t.Fatal("a save over the limit was put")
	}
	open(s, v("t1"), "a.txt=one", Download)
	// A PUT that is refused is the save's error, and leaves no version.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "denied", http.StatusForbidden) }))
	defer bad.Close()
	if _, err := s.Save(ctx, "conv-1", Version{Name: "t5", URL: bad.URL + "/x"}); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("a refused put: %v", err)
	}
	if _, err := os.Stat(s.version("conv-1")); err == nil {
		t.Fatal("a refused put left a version")
	}

	// Prune removes copies not used for maxAge, saved or not, and leftover
	// restores and saves, and keeps the rest.
	old := time.Now().Add(-48 * time.Hour)
	save(s, v("t6"))
	os.Chtimes(s.version("conv-1"), old, old)
	os.Chtimes(s.dir("conv-1"), old, old)
	os.MkdirAll(s.dir("conv-2"), 0o755) // never saved
	os.Chtimes(s.dir("conv-2"), old, old)
	os.MkdirAll(filepath.Join(s.Cache, "conv-3.restore-1"), 0o755)
	os.Chtimes(filepath.Join(s.Cache, "conv-3.restore-1"), old, old)
	os.WriteFile(filepath.Join(s.Cache, "conv-5.save-1.tar.zst"), nil, 0o644)
	os.Chtimes(filepath.Join(s.Cache, "conv-5.save-1.tar.zst"), old, old)
	os.MkdirAll(s.dir("conv-4"), 0o755) // in use
	s.Prune(24 * time.Hour)
	if got := list(t, s.Cache); got != "conv-4/" {
		t.Fatalf("after Prune: %q", got)
	}
}

// The local copies are kept within MaxTotal: the copies released longest
// ago go first, a copy a turn has open never does, and a copy left by an
// earlier run counts too.
// F-WS-04, F-WS-04 A1. F-WS-05 A1.
func TestStoreEvicts(t *testing.T) {
	_, srv := newBucket(t)
	ctx := context.Background()
	s := &Store{Cache: t.TempDir(), MaxTotal: 10}
	base := time.Now().Add(-time.Hour)
	files(t, s.dir("conv-old"), map[string]string{"x": "12345678"})
	os.Chtimes(s.dir("conv-old"), base.Add(-time.Hour), base.Add(-time.Hour))
	turn := func(id, content string, at time.Time) {
		t.Helper()
		dir, _, err := s.Open(ctx, id, nil)
		if err != nil {
			t.Fatal(err)
		}
		files(t, dir, map[string]string{"f": content})
		if err = s.Release(ctx, id); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(dir, at, at)
	}
	turn("conv-a", "aaaa", base) // 12 bytes with conv-old: it goes
	if _, err := os.Stat(s.dir("conv-old")); err == nil {
		t.Fatal("a copy from an earlier run was not counted")
	}
	turn("conv-b", "bbbb", base.Add(time.Minute))

	// conv-c, 12 bytes with a and b: conv-a goes. Then conv-c is open
	// again, as the oldest copy.
	v := &Version{Name: "c1", URL: srv.URL + "/conv-c/c1"}
	turn("conv-c", "cccc", base)
	if _, err := s.Save(ctx, "conv-c", *v); err != nil {
		t.Fatal(err)
	}
	if _, how, err := s.Open(ctx, "conv-c", v); err != nil || how != Local {
		t.Fatalf("reopen: %s %v", how, err)
	}
	os.Chtimes(s.dir("conv-c"), base.Add(-2*time.Hour), base.Add(-2*time.Hour))

	turn("conv-d", "dddd", time.Now()) // 12 bytes: conv-c is older but open, so conv-b goes
	if got := list(t, s.Cache); got != "conv-c/ conv-c/f=cccc conv-d/ conv-d/f=dddd" {
		t.Fatalf("after eviction: %q", got)
	}
	s.Prune(time.Minute)
	if _, err := os.Stat(s.dir("conv-c")); err != nil {
		t.Fatal("Prune removed a copy a turn has open")
	}
	if err := (&Store{MaxTotal: 1}).CheckLimits(); err == nil {
		t.Fatal("a cache smaller than one workspace was accepted")
	}
}

// RemoveAll removes a tree with read-only directories in it, as a Go
// module cache has.
// F-WS-04 3.
func TestRemoveAll(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ws")
	ro := filepath.Join(dir, "mod", "pkg")
	if err := os.MkdirAll(ro, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ro, "a.go"), []byte("package a"), 0o444); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{ro, filepath.Dir(ro)} {
		if err := os.Chmod(d, 0o555); err != nil {
			t.Fatal(err)
		}
	}
	if err := RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("still there: %v", err)
	}
}

// A bad id is refused by Open, Save and Release, a GET that fails other
// than with 404 fails the open, and Prune fails on a cache it cannot list.
// F-WS-01 E1, E2. F-WS-02 E1. F-WS-03 E1. F-WS-05 E1.
func TestStoreRefusals(t *testing.T) {
	ctx := context.Background()
	s := &Store{Cache: t.TempDir()}
	if _, _, err := s.Open(ctx, "a/b", nil); err == nil {
		t.Error("open: a bad id")
	}
	if _, err := s.Save(ctx, "a/b", Version{Name: "v", URL: "http://127.0.0.1:1/v"}); err == nil {
		t.Error("save: a bad id")
	}
	if err := s.Release(ctx, "a/b"); err == nil {
		t.Error("release: a bad id")
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "denied", http.StatusForbidden) }))
	defer bad.Close()
	if _, _, err := s.Open(ctx, "conv-1", &Version{Name: "v", URL: bad.URL + "/v"}); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("open: a refused get: %v", err)
	}
	if err := (&Store{Cache: filepath.Join(t.TempDir(), "gone")}).Prune(time.Hour); err == nil {
		t.Error("prune: no cache")
	}
}
