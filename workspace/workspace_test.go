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
	filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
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
	if err := pack(src, &buf, 1<<20); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if err := extract(&buf, dst); err != nil {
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

	if err := pack(src, &bytes.Buffer{}, 10); !errors.Is(err, ErrTooLarge) {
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
		if err := extract(&buf, dst); err == nil {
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

// Against a real S3 store:
//
//	WORKSPACE_TEST_S3=host:9000 WORKSPACE_TEST_KEY=... WORKSPACE_TEST_SECRET=... go test ./workspace
func TestStore(t *testing.T) {
	endpoint := os.Getenv("WORKSPACE_TEST_S3")
	if endpoint == "" {
		t.Skip("set WORKSPACE_TEST_S3, WORKSPACE_TEST_KEY and WORKSPACE_TEST_SECRET")
	}
	client, err := minio.New(endpoint, &minio.Options{Creds: credentials.NewStaticV4(os.Getenv("WORKSPACE_TEST_KEY"), os.Getenv("WORKSPACE_TEST_SECRET"), "")})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := &Store{Client: client, Bucket: "agent-workspaces-test", Cache: t.TempDir()}
	if err := s.EnsureBucket(ctx, 7); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		client.RemoveObject(ctx, s.Bucket, "conv-1.tar.zst", minio.RemoveObjectOptions{})
		client.RemoveBucket(ctx, s.Bucket)
	})
	if rules, err := client.GetBucketLifecycle(ctx, s.Bucket); err != nil || len(rules.Rules) != 1 || rules.Rules[0].Expiration.Days != 7 {
		t.Fatalf("lifecycle: %+v %v", rules, err)
	}

	dir, err := s.Open(ctx, "conv-1")
	if err != nil || list(t, dir) != "" {
		t.Fatalf("new: %v %q", err, list(t, dir))
	}
	files(t, dir, map[string]string{"a.txt": "one", ".cache/x": "cache"})
	if err := s.Save(ctx, "conv-1"); err != nil {
		t.Fatal(err)
	}

	// Same pod, next turn: the local copy is used, cache and all.
	if dir, err := s.Open(ctx, "conv-1"); err != nil || list(t, dir) != ".cache/ .cache/x=cache a.txt=one" {
		t.Fatalf("cached: %v %q", err, list(t, dir))
	}
	// Another pod: downloaded, without the cache.
	other := &Store{Client: client, Bucket: s.Bucket, Cache: t.TempDir()}
	if dir, err := other.Open(ctx, "conv-1"); err != nil || list(t, dir) != "a.txt=one" {
		t.Fatalf("downloaded: %v %q", err, list(t, dir))
	}
	// The other pod saves a change; the first pod's copy is now stale.
	os.WriteFile(filepath.Join(other.dir("conv-1"), "a.txt"), []byte("two"), 0o644)
	if err := other.Save(ctx, "conv-1"); err != nil {
		t.Fatal(err)
	}
	if dir, err := s.Open(ctx, "conv-1"); err != nil || list(t, dir) != "a.txt=two" {
		t.Fatalf("stale: %v %q", err, list(t, dir))
	}
	// Expired (gone from the bucket): an empty workspace.
	client.RemoveObject(ctx, s.Bucket, "conv-1.tar.zst", minio.RemoveObjectOptions{})
	if dir, err := s.Open(ctx, "conv-1"); err != nil || list(t, dir) != "" {
		t.Fatalf("expired: %v %q", err, list(t, dir))
	}
	if _, err := s.Open(ctx, "../x"); err == nil {
		t.Fatal("bad id accepted")
	}
	os.Chtimes(s.etag("conv-1"), time.Now().Add(-48*time.Hour), time.Now().Add(-48*time.Hour))
	s.Save(ctx, "conv-1")
	os.Chtimes(s.etag("conv-1"), time.Now().Add(-48*time.Hour), time.Now().Add(-48*time.Hour))
	s.Prune(24 * time.Hour)
	if _, err := os.Stat(s.dir("conv-1")); err == nil {
		t.Fatal("Prune kept an old copy")
	}
}
