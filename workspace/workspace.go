// Package workspace keeps one directory per conversation. While the
// conversation is in use, the directory is on local disk. Between turns it
// is stored as a single tar.zst object in an S3 bucket (such as Garage).
// A lifecycle rule on the bucket, set by the deployment (the stack's
// objectstore-init job), removes a workspace that no turn has saved for 7
// days.
package workspace

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/minio/minio-go/v7"
)

// Store keeps workspaces in an S3 bucket, with local copies in Cache.
type Store struct {
	Client  *minio.Client
	Bucket  string
	Cache   string // local directory that holds the workspaces in use
	MaxSize int64  // the most file content a workspace may hold, in bytes; 0 means 1GB
}

// ErrTooLarge is returned by Save for a workspace larger than MaxSize. The
// workspace is not saved, and the previously saved one is kept.
var ErrTooLarge = errors.New("workspace: over its size limit")

var validID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// skipped reports whether a directory is left out of the saved workspace.
// These are caches that can be rebuilt. They stay on local disk as long as
// the workspace is cached there.
func skipped(rel string, d fs.DirEntry) bool {
	if !d.IsDir() {
		return false
	}
	return rel == ".cache" || d.Name() == "__pycache__" || d.Name() == ".cache" && path.Base(path.Dir(rel)) == "node_modules"
}

func (s *Store) key(id string) string  { return id + ".tar.zst" }
func (s *Store) dir(id string) string  { return filepath.Join(s.Cache, id) }
func (s *Store) etag(id string) string { return filepath.Join(s.Cache, id+".etag") }

// Open returns the local directory of conversation id's workspace, with
// the same content as the last saved version. If the local copy is that
// version, it is used; otherwise the workspace is downloaded. A
// conversation with no saved workspace, or one that expired, gets an empty
// directory.
func (s *Store) Open(ctx context.Context, id string) (string, error) {
	if !validID.MatchString(id) {
		return "", fmt.Errorf("workspace: bad conversation id %q", id)
	}
	dir := s.dir(id)
	info, err := s.Client.StatObject(ctx, s.Bucket, s.key(id), minio.StatObjectOptions{})
	if minio.ToErrorResponse(err).Code == minio.NoSuchKey {
		if err := s.drop(id); err != nil {
			return "", err
		}
		return dir, os.MkdirAll(dir, 0o755)
	}
	if err != nil {
		return "", err
	}
	if local, err := os.ReadFile(s.etag(id)); err == nil && string(local) == info.ETag {
		if _, err := os.Stat(dir); err == nil {
			now := time.Now()
			os.Chtimes(s.etag(id), now, now) // mark as in use, for Prune
			return dir, nil
		}
	}

	obj, err := s.Client.GetObject(ctx, s.Bucket, s.key(id), minio.GetObjectOptions{})
	if err != nil {
		return "", err
	}
	defer obj.Close()
	tmp, err := os.MkdirTemp(s.Cache, id+".restore-")
	if err != nil {
		return "", err
	}
	// A workspace was uploaded by the runtime itself, so the only limit is
	// the decoder's window. Lowering MaxSize must not lock a conversation
	// out of what it saved earlier.
	if err := Extract(obj, tmp, Limits{}); err != nil {
		removeAll(tmp)
		return "", fmt.Errorf("workspace: restore %s: %w", id, err)
	}
	if err := s.drop(id); err != nil {
		removeAll(tmp)
		return "", err
	}
	if err := os.Rename(tmp, dir); err != nil {
		return "", err
	}
	return dir, os.WriteFile(s.etag(id), []byte(info.ETag), 0o644)
}

// Save uploads the workspace. Call it only when nothing is running in it
// anymore.
func (s *Store) Save(ctx context.Context, id string) error {
	if !validID.MatchString(id) {
		return fmt.Errorf("workspace: bad conversation id %q", id)
	}
	max := s.maxSize()
	pr, pw := io.Pipe()
	go func() { pw.CloseWithError(Pack(s.dir(id), pw, max)) }()
	info, err := s.Client.PutObject(ctx, s.Bucket, s.key(id), pr, -1, minio.PutObjectOptions{ContentType: "application/zstd"})
	pr.CloseWithError(err) // stop Pack if the upload failed first
	if err != nil {
		return err
	}
	return os.WriteFile(s.etag(id), []byte(info.ETag), 0o644)
}

func (s *Store) maxSize() int64 {
	if s.MaxSize <= 0 {
		return 1 << 30
	}
	return s.MaxSize
}

// humanSize formats n bytes in MB, or in KB if it is under 1MB.
func humanSize(n int64) string {
	if n >= 1<<20 {
		return fmt.Sprintf("%dMB", n>>20)
	}
	return fmt.Sprintf("%dKB", n>>10)
}

// Prune removes local copies that no turn has opened for maxAge. Saved
// workspaces stay in the bucket.
func (s *Store) Prune(maxAge time.Duration) error {
	tags, err := filepath.Glob(filepath.Join(s.Cache, "*.etag"))
	if err != nil {
		return err
	}
	for _, t := range tags {
		if info, err := os.Stat(t); err == nil && time.Since(info.ModTime()) > maxAge {
			s.drop(strings.TrimSuffix(filepath.Base(t), ".etag"))
		}
	}
	return nil
}

func (s *Store) drop(id string) error {
	os.Remove(s.etag(id))
	return removeAll(s.dir(id))
}

// removeAll is like os.RemoveAll, but also removes directories that a
// command made read-only, such as a Go module cache.
func removeAll(dir string) error {
	if os.RemoveAll(dir) == nil {
		return nil
	}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			os.Chmod(p, 0o755)
		}
		return nil
	})
	return os.RemoveAll(dir)
}

// Pack writes dir to w as tar.zst, the format of both a saved workspace
// and a skill bundle. It leaves out caches (see skipped) and stops with
// ErrTooLarge once file content exceeds max bytes. It does not follow
// symlinks: they are stored as links, and files are opened through an
// os.Root, so nothing outside dir is read.
func Pack(dir string, w io.Writer, max int64) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	zw, err := zstd.NewWriter(w, zstd.WithEncoderLevel(zstd.SpeedDefault))
	if err != nil {
		return err
	}
	tw := tar.NewWriter(zw)
	var total int64
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if rel == "." {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if skipped(rel, d) {
			return filepath.SkipDir
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		var link string
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			if link, err = root.Readlink(rel); err != nil {
				return err
			}
		case info.IsDir(), info.Mode().IsRegular():
		default:
			return nil // sockets, pipes, devices
		}
		h, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		h.Name, h.Uname, h.Gname = rel, "", ""
		if info.IsDir() {
			h.Name += "/"
		}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		if total += info.Size(); total > max {
			return ErrTooLarge
		}
		f, err := root.Open(rel)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.CopyN(tw, f, info.Size())
		return err
	})
	if err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return zw.Close()
}

// Limits caps what Extract unpacks, so a small archive cannot fill the disk
// or memory. An archive that exceeds a limit fails with ErrTooLarge. A zero
// field means no limit.
type Limits struct {
	Bytes   int64 // bytes of file content
	Entries int   // files, directories and links
	// Window is the largest zstd window the decoder accepts, which is its
	// memory use per stream. 0 means 128MB, the window zstd's --long=27
	// produces.
	Window uint64
}

// Extract unpacks a tar.zst stream into dir, which must be empty, within
// limits. Every write goes through an os.Root, so no entry, and no symlink
// created by an entry, can reach outside dir.
func Extract(r io.Reader, dir string, limits Limits) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if limits.Window == 0 {
		limits.Window = 128 << 20
	}
	zr, err := zstd.NewReader(r, zstd.WithDecoderMaxWindow(limits.Window), zstd.WithDecoderConcurrency(1))
	if err != nil {
		return err
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	type stamp struct {
		name string
		t    time.Time
		mode fs.FileMode
	}
	var dirs []stamp
	var total int64
	entries := 0
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if entries++; limits.Entries > 0 && entries > limits.Entries {
			return fmt.Errorf("%w: more than %d entries", ErrTooLarge, limits.Entries)
		}
		if h.Typeflag == tar.TypeReg {
			if total += h.Size; limits.Bytes > 0 && total > limits.Bytes {
				return fmt.Errorf("%w: more than %s of files", ErrTooLarge, humanSize(limits.Bytes))
			}
		}
		name := path.Clean(h.Name)
		if !fs.ValidPath(name) || name == "." {
			return fmt.Errorf("bad entry %q", h.Name)
		}
		if parent := path.Dir(name); parent != "." {
			if err := root.MkdirAll(parent, 0o755); err != nil {
				return err
			}
		}
		mode := fs.FileMode(h.Mode).Perm()
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o755); err != nil {
				return err
			}
			dirs = append(dirs, stamp{name, h.ModTime, mode})
		case tar.TypeSymlink:
			if err := root.Symlink(h.Linkname, name); err != nil {
				return err
			}
		case tar.TypeReg:
			f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode|0o200)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
			root.Chmod(name, mode)
			root.Chtimes(name, h.ModTime, h.ModTime)
		}
	}
	// Set directory modes and times last, since writing into them changed
	// their times.
	for i := len(dirs) - 1; i >= 0; i-- {
		root.Chmod(dirs[i].name, dirs[i].mode|0o700)
		root.Chtimes(dirs[i].name, dirs[i].t, dirs[i].t)
	}
	return nil
}
