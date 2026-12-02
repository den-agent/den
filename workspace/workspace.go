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
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/minio/minio-go/v7"

	"github.com/den-agent/harness/telemetry"
)

// Store keeps workspaces in an S3 bucket, with local copies in Cache.
type Store struct {
	Client  *minio.Client
	Bucket  string
	Cache   string // local directory that holds the workspaces in use
	MaxSize int64  // the most file content a workspace may hold, in bytes; 0 means 1GB

	mu sync.Mutex // between Open's use of a local copy and Prune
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

func (*Store) key(id string) string    { return id + ".tar.zst" }
func (s *Store) dir(id string) string  { return filepath.Join(s.Cache, id) }
func (s *Store) etag(id string) string { return filepath.Join(s.Cache, id+".etag") }

// A local copy has an etag file, the ETag of the saved version, only while
// it is that version: from a Save until the next Open, which removes it.
// A copy changed by a turn whose Save failed then has none, and the next
// Open downloads the saved version instead of using it.

// Open returns the local directory of conversation id's workspace, with
// the same content as the last saved version. If the local copy is that
// version, it is used; otherwise the workspace is downloaded. A
// conversation with no saved workspace, or one that expired, gets an empty
// directory. The span says which of the three it was.
func (s *Store) Open(ctx context.Context, id string) (_ string, err error) {
	ctx, span := telemetry.Start(ctx, "open workspace")
	defer func() { telemetry.End(span, err) }()
	if !validID.MatchString(id) {
		return "", fmt.Errorf("workspace: bad conversation id %q", id)
	}
	dir := s.dir(id)
	info, err := s.Client.StatObject(ctx, s.Bucket, s.key(id), minio.StatObjectOptions{})
	if minio.ToErrorResponse(err).Code == minio.NoSuchKey {
		span.SetAttributes(telemetry.Restore.String("new"))
		if err = s.drop(id); err != nil {
			return "", err
		}
		return dir, errors.Join(os.MkdirAll(dir, 0o755), touch(dir))
	}
	if err != nil {
		return "", err
	}
	span.SetAttributes(telemetry.WorkspaceBytes.Int64(info.Size))
	if s.useLocal(id, info.ETag) {
		span.SetAttributes(telemetry.Restore.String("local"))
		return dir, nil
	}
	span.SetAttributes(telemetry.Restore.String("download"))

	obj, err := s.Client.GetObject(ctx, s.Bucket, s.key(id), minio.GetObjectOptions{})
	if err != nil {
		return "", err
	}
	defer func() { _ = obj.Close() }()
	tmp, err := os.MkdirTemp(s.Cache, id+".restore-")
	if err != nil {
		return "", err
	}
	// A workspace was uploaded by the runtime itself, so the only limit is
	// the decoder's window. Lowering MaxSize must not lock a conversation
	// out of what it saved earlier.
	if err := Extract(obj, tmp, Limits{}); err != nil {
		_ = RemoveAll(tmp)
		return "", fmt.Errorf("workspace: restore %s: %w", id, err)
	}
	if err := s.drop(id); err != nil {
		_ = RemoveAll(tmp)
		return "", err
	}
	if err := os.Rename(tmp, dir); err != nil {
		return "", err
	}
	return dir, touch(dir)
}

// useLocal reports whether the local copy is the saved version etag, and
// if so takes it: it removes the etag file and marks the copy as in use.
func (s *Store) useLocal(id, etag string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if local, err := os.ReadFile(s.etag(id)); err != nil || string(local) != etag {
		return false
	}
	if os.Remove(s.etag(id)) != nil || touch(s.dir(id)) != nil {
		return false
	}
	return true
}

// touch marks a directory as in use, for Prune.
func touch(dir string) error {
	now := time.Now()
	return os.Chtimes(dir, now, now)
}

// Save uploads the workspace, in a span of its own. Call it only when
// nothing is running in it anymore.
func (s *Store) Save(ctx context.Context, id string) (err error) {
	ctx, span := telemetry.Start(ctx, "save workspace")
	defer func() { telemetry.End(span, err) }()
	if !validID.MatchString(id) {
		return fmt.Errorf("workspace: bad conversation id %q", id)
	}
	limit := s.maxSize()
	pr, pw := io.Pipe()
	go func() { _ = pw.CloseWithError(Pack(s.dir(id), pw, limit)) }()
	// Of unknown size, the upload is in parts of PartSize, each held in
	// memory; without it minio-go plans for 5TB and holds 528MB a part.
	info, err := s.Client.PutObject(ctx, s.Bucket, s.key(id), pr, -1, minio.PutObjectOptions{ContentType: "application/zstd", PartSize: 16 << 20})
	_ = pr.CloseWithError(err) // stop Pack if the upload failed first
	if err != nil {
		return err
	}
	span.SetAttributes(telemetry.WorkspaceBytes.Int64(info.Size))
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

// Prune removes local copies that no turn has opened or saved for
// maxAge, and what restores and failed saves left behind. Saved
// workspaces stay in the bucket. maxAge must be longer than a turn.
func (s *Store) Prune(maxAge time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.Cache)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() {
			if id, ok := strings.CutSuffix(name, ".etag"); ok {
				if _, err := os.Stat(s.dir(id)); err != nil {
					_ = os.Remove(s.etag(id)) // its copy is gone
				}
			}
			continue
		}
		last, err := os.Stat(filepath.Join(s.Cache, name))
		if err != nil {
			continue
		}
		if tag, err := os.Stat(s.etag(name)); err == nil && tag.ModTime().After(last.ModTime()) {
			last = tag // saved since it was opened
		}
		if time.Since(last.ModTime()) > maxAge {
			if validID.MatchString(name) {
				_ = s.drop(name) // the next prune tries again
			} else {
				_ = RemoveAll(filepath.Join(s.Cache, name)) // a restore that did not finish
			}
		}
	}
	return nil
}

func (s *Store) drop(id string) error {
	_ = os.Remove(s.etag(id)) // there is none unless the copy was saved
	return RemoveAll(s.dir(id))
}

// RemoveAll is like [os.RemoveAll], but also removes directories that a
// command made read-only, such as a Go module cache.
func RemoveAll(dir string) error {
	if os.RemoveAll(dir) == nil {
		return nil
	}
	// Through an os.Root, so that a symlink put in place of a directory
	// does not lead the chmod outside dir. The second RemoveAll reports
	// what is still in the way.
	if root, err := os.OpenRoot(dir); err == nil {
		_ = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				_ = root.Chmod(p, 0o755)
			}
			return nil
		})
		_ = root.Close()
	}
	return os.RemoveAll(dir)
}

// Pack writes dir to w as tar.zst, the format of both a saved workspace
// and a skill bundle. It leaves out caches (see skipped) and stops with
// ErrTooLarge once file content exceeds limit bytes. It does not follow
// symlinks: they are stored as links, and files are opened through an
// [os.Root], so nothing outside dir is read.
func Pack(dir string, w io.Writer, limit int64) error {
	return packTar(dir, w, limit, false)
}

// PackStable is Pack for content that is named by its hash, such as a
// skill bundle: the same files give the same bytes. It stores no times
// and no owners, and only whether a file is executable of its mode, so a
// checkout, a touch or another umask does not change the hash.
func PackStable(dir string, w io.Writer, limit int64) error {
	return packTar(dir, w, limit, true)
}

// PackRootStable is PackStable for a directory opened as an [os.Root],
// such as one found through the root of a workspace: the walk, too, goes
// through the root, so no path on the way to a file can lead out of it.
func PackRootStable(root *os.Root, w io.Writer, limit int64) error {
	return packRoot(root, w, limit, true)
}

func packTar(dir string, w io.Writer, limit int64, stable bool) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return packRoot(root, w, limit, stable)
}

func packRoot(root *os.Root, w io.Writer, limit int64, stable bool) error {
	zw, err := zstd.NewWriter(w, zstd.WithEncoderLevel(zstd.SpeedDefault))
	if err != nil {
		return err
	}
	tw := tar.NewWriter(zw)
	var total int64
	err = fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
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
		if stable {
			h.ModTime, h.AccessTime, h.ChangeTime = time.Unix(0, 0), time.Time{}, time.Time{}
			h.Uid, h.Gid = 0, 0
			switch {
			case info.IsDir(), info.Mode().IsRegular() && info.Mode()&0o111 != 0:
				h.Mode = 0o755
			case info.Mode().IsRegular():
				h.Mode = 0o644
			default: // a link's mode is not used
			}
		}
		if err = tw.WriteHeader(h); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		if total += info.Size(); total > limit {
			return ErrTooLarge
		}
		f, err := root.Open(rel)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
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
}

// maxWindow is the largest zstd window Extract accepts, which is its
// memory use per stream: 128MB, the window zstd's --long=27 produces.
const maxWindow = 128 << 20

// Extract unpacks a tar.zst stream into dir, which must be empty, within
// limits. Every write goes through an [os.Root], so no entry, and no symlink
// created by an entry, can reach outside dir.
func Extract(r io.Reader, dir string, limits Limits) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	zr, err := zstd.NewReader(r, zstd.WithDecoderMaxWindow(maxWindow), zstd.WithDecoderConcurrency(1))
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
		entries++
		if limits.Entries > 0 && entries > limits.Entries {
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
		mode := fs.FileMode(h.Mode & 0o777)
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
			_, err = io.CopyN(f, tr, h.Size) // counted in total above
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
			_ = root.Chmod(name, mode) // the content is what matters
			_ = root.Chtimes(name, h.ModTime, h.ModTime)
		default:
			// Other entries (hard links, devices) are left out, as Pack does.
		}
	}
	// Set directory modes and times last, since writing into them changed
	// their times.
	for _, dir := range slices.Backward(dirs) {
		_ = root.Chmod(dir.name, dir.mode|0o700)
		_ = root.Chtimes(dir.name, dir.t, dir.t)
	}
	return nil
}
