package workspace

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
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
}

// A tampered archive cannot write outside the directory.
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

// TestStore runs against a real S3 store, with a bucket the key can write
// to:
//
//	WORKSPACE_TEST_S3=host:3900 WORKSPACE_TEST_BUCKET=... WORKSPACE_TEST_KEY=... WORKSPACE_TEST_SECRET=... go test ./workspace
func TestStore(t *testing.T) {
	endpoint := os.Getenv("WORKSPACE_TEST_S3")
	if endpoint == "" {
		t.Skip("set WORKSPACE_TEST_S3, WORKSPACE_TEST_BUCKET, WORKSPACE_TEST_KEY and WORKSPACE_TEST_SECRET")
	}
	client, err := minio.New(endpoint, &minio.Options{Creds: credentials.NewStaticV4(os.Getenv("WORKSPACE_TEST_KEY"), os.Getenv("WORKSPACE_TEST_SECRET"), ""), Region: "us-east-1"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := &Store{Client: client, Bucket: os.Getenv("WORKSPACE_TEST_BUCKET"), Cache: t.TempDir()}
	t.Cleanup(func() {
		client.RemoveObject(ctx, s.Bucket, "conv-1.tar.zst", minio.RemoveObjectOptions{})
	})

	dir, err := s.Open(ctx, "conv-1")
	if err != nil || list(t, dir) != "" {
		t.Fatalf("new: %v %q", err, list(t, dir))
	}
	files(t, dir, map[string]string{"a.txt": "one", ".cache/x": "cache"})
	if err = s.Save(ctx, "conv-1"); err != nil {
		t.Fatal(err)
	}

	// Same pod, next turn: the local copy is used, including the cache.
	if dir, err = s.Open(ctx, "conv-1"); err != nil || list(t, dir) != ".cache/ .cache/x=cache a.txt=one" {
		t.Fatalf("cached: %v %q", err, list(t, dir))
	}
	// Another pod: the workspace is downloaded, without the cache.
	other := &Store{Client: client, Bucket: s.Bucket, Cache: t.TempDir()}
	if dir, err = other.Open(ctx, "conv-1"); err != nil || list(t, dir) != "a.txt=one" {
		t.Fatalf("downloaded: %v %q", err, list(t, dir))
	}
	// The other pod saves a change, so the first pod's copy is now stale.
	os.WriteFile(filepath.Join(other.dir("conv-1"), "a.txt"), []byte("two"), 0o644)
	if err = other.Save(ctx, "conv-1"); err != nil {
		t.Fatal(err)
	}
	if dir, err = s.Open(ctx, "conv-1"); err != nil || list(t, dir) != "a.txt=two" {
		t.Fatalf("stale: %v %q", err, list(t, dir))
	}
	// Expired (removed from the bucket): the workspace is empty.
	client.RemoveObject(ctx, s.Bucket, "conv-1.tar.zst", minio.RemoveObjectOptions{})
	if dir, err = s.Open(ctx, "conv-1"); err != nil || list(t, dir) != "" {
		t.Fatalf("expired: %v %q", err, list(t, dir))
	}
	if _, err := s.Open(ctx, "../x"); err == nil {
		t.Fatal("bad id accepted")
	}

	// A turn whose Save failed leaves its changes in the local copy; the
	// next turn gets the saved version, not them.
	files(t, dir, map[string]string{"a.txt": "saved"})
	if err := s.Save(ctx, "conv-1"); err != nil {
		t.Fatal(err)
	}
	dir, _ = s.Open(ctx, "conv-1")
	files(t, dir, map[string]string{"a.txt": "unsaved"})
	small := &Store{Client: client, Bucket: s.Bucket, Cache: s.Cache, MaxSize: 1}
	if err := small.Save(ctx, "conv-1"); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("save over the limit: %v", err)
	}
	if dir, err := s.Open(ctx, "conv-1"); err != nil || list(t, dir) != "a.txt=saved" {
		t.Fatalf("after a failed save: %v %q", err, list(t, dir))
	}

	// Prune removes copies not used for maxAge, saved or not, and leftover
	// restores, and keeps the rest.
	old := time.Now().Add(-48 * time.Hour)
	s.Save(ctx, "conv-1")
	os.Chtimes(s.etag("conv-1"), old, old)
	os.Chtimes(s.dir("conv-1"), old, old)
	os.MkdirAll(s.dir("conv-2"), 0o755) // its first save failed
	os.Chtimes(s.dir("conv-2"), old, old)
	os.MkdirAll(filepath.Join(s.Cache, "conv-3.restore-1"), 0o755)
	os.Chtimes(filepath.Join(s.Cache, "conv-3.restore-1"), old, old)
	os.MkdirAll(s.dir("conv-4"), 0o755) // in use
	s.Prune(24 * time.Hour)
	if got := list(t, s.Cache); got != "conv-4/" {
		t.Fatalf("after Prune: %q", got)
	}
}

// removeAll removes a tree with read-only directories in it, as a Go
// module cache has.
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
	if err := removeAll(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("still there: %v", err)
	}
}
