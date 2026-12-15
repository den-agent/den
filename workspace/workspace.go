// Package workspace keeps one directory per conversation. While the
// conversation is in use, the directory is on local disk. Between turns it
// is a single tar.zst object that the caller keeps: each turn names the
// version it starts from and the one it is saved as, each with a URL the
// caller signed (api.Workspace). How long a version lasts is the caller's
// to decide.
package workspace

import (
	"archive/tar"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"
	"go.opentelemetry.io/otel/trace"

	"github.com/den-agent/den/fetch"
	"github.com/den-agent/den/telemetry"
)

// Store keeps the local copies of workspaces in Cache, and fetches and
// saves them by the URLs a turn gives. A turn opens its workspace with
// Open and gives it back with Release; the copy stays, so the next turn
// of the conversation on this runtime need not fetch it.
type Store struct {
	Cache   string // local directory that holds the workspaces in use
	MaxSize int64  // the most file content a workspace may hold, in bytes; 0 means defaultMaxSize (R-WS-05)
	// MaxTotal is how much the local copies may take together, in bytes;
	// 0 means defaultMaxTotal. When an Open or a Release finds them over
	// it, the copies released longest ago are removed; a copy a turn has
	// open is counted but never removed (R-WS-06).
	MaxTotal int64
	// Log receives a line for each copy removed to make room, the sign
	// that the workspaces in use outgrow MaxTotal. nil means slog.Default().
	Log *slog.Logger

	mu    sync.Mutex       // between Open's use of a local copy, Release, eviction and Prune
	open  map[string]int   // how many turns have each workspace open; under mu
	sizes map[string]int64 // each copy's size when last measured: on download and on release; under mu
}

// CheckLimits reports limits that cannot work together: one workspace
// must fit in the cache (R-WS-06).
func (s *Store) CheckLimits() error {
	if s.maxSize() > s.maxTotal() {
		return fmt.Errorf("a workspace may hold %dMB, over the cache's %dMB", s.maxSize()>>20, s.maxTotal()>>20)
	}
	return nil
}

// Version is a saved version of a workspace: the caller's name for it
// and its URL, a GET to restore it or a PUT to save it.
type Version struct {
	Name string
	URL  string
}

// How Open restored a workspace.
const (
	Local    = "local"    // the local copy was the version asked for
	Download = "download" // the version was fetched
	New      = "new"      // no version was asked for: empty
	Missing  = "missing"  // the version's URL answered 404: empty
)

// ErrTooLarge is returned by Save for a workspace larger than MaxSize. The
// workspace is not saved.
var ErrTooLarge = errors.New("workspace: over its size limit")

var validID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// ValidVersion is what a version's name may be.
var ValidVersion = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

// skipped reports whether a directory is left out of the saved workspace:
// a cache (R-WS-03).
func skipped(rel string, d fs.DirEntry) bool {
	if !d.IsDir() {
		return false
	}
	return rel == ".cache" || d.Name() == "__pycache__" || d.Name() == ".cache" && path.Base(path.Dir(rel)) == "node_modules"
}

func (s *Store) dir(id string) string     { return filepath.Join(s.Cache, id) }
func (s *Store) version(id string) string { return filepath.Join(s.Cache, id+".version") }

// A local copy has a version file, the name of the version it is, only
// while it is that version (R-WS-01).

// Open returns the local directory of conversation id's workspace, with
// the content of version from, and how it got it (Local, Download, New or
// Missing). A local copy of that version is used; otherwise it is fetched.
// No version, or one whose URL answers 404, gives an empty directory. The
// span says which it was. It is F-WS-01.
func (s *Store) Open(ctx context.Context, id string, from *Version) (_, restored string, err error) {
	ctx, span := telemetry.Start(ctx, "open workspace")
	defer func() {
		if restored != "" {
			span.SetAttributes(telemetry.Restore.String(restored))
		}
		telemetry.End(span, err)
	}()
	// 1.
	if !validID.MatchString(id) {
		return "", "", fmt.Errorf("workspace: bad conversation id %q", id) // E1
	}
	dir := s.dir(id)
	defer func() {
		if err == nil {
			s.fit(ctx, id) // 6.
		}
	}()
	empty := func(how string) (string, string, error) {
		if derr := s.drop(id); derr != nil {
			return "", "", derr // E4
		}
		if merr := errors.Join(os.MkdirAll(dir, 0o755), touch(dir)); merr != nil {
			return "", "", merr // E4
		}
		s.opened(id, 0)
		return dir, how, nil
	}
	// 2.
	if from == nil { // A1
		return empty(New)
	}
	if s.useLocal(id, from.Name) { // A2
		return dir, Local, nil
	}
	// 3.
	body, err := fetch.Get(ctx, from.URL)
	if se, ok := errors.AsType[*fetch.StatusError](err); ok && se.Code == http.StatusNotFound { // A3
		return empty(Missing)
	}
	if err != nil {
		return "", "", err // E2
	}
	defer func() { _ = body.Close() }()
	// 4.
	tmp, err := os.MkdirTemp(s.Cache, id+".restore-")
	if err != nil {
		return "", "", err // E4
	}
	n := &counter{r: body}
	if xerr := Extract(n, tmp, Limits{}); xerr != nil { // E3 · R-WS-02
		_ = RemoveAll(tmp)
		return "", "", fmt.Errorf("workspace: restore %s: %w", fetch.Shown(from.URL), xerr)
	}
	span.SetAttributes(telemetry.WorkspaceBytes.Int64(n.n))
	// 5.
	size, err := dirSize(tmp)
	if err != nil {
		_ = RemoveAll(tmp)
		return "", "", err // E4
	}
	if err := s.drop(id); err != nil {
		_ = RemoveAll(tmp)
		return "", "", err // E4
	}
	if err := os.Rename(tmp, dir); err != nil {
		return "", "", err // E4
	}
	if err := touch(dir); err != nil {
		return "", "", err // E4
	}
	s.opened(id, size)
	return dir, Download, nil
}

// opened marks a fresh copy, of the given size, as open.
func (s *Store) opened(id string, size int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.markOpen(id)
	s.sizes[id] = size
}

// markOpen counts one more turn that has the workspace open. The caller
// holds s.mu.
func (s *Store) markOpen(id string) {
	if s.open == nil {
		s.open, s.sizes = map[string]int{}, map[string]int64{}
	}
	s.open[id]++
}

// Release gives back a workspace a turn opened, once nothing runs in it
// and it is saved, if it is. Its copy stays for the next turn: it is
// measured, marked as just used, and the copies are brought within
// MaxTotal. It is F-WS-03.
func (s *Store) Release(ctx context.Context, id string) error {
	if !validID.MatchString(id) {
		return fmt.Errorf("workspace: bad conversation id %q", id) // E1
	}
	// 1.
	size, err := dirSize(s.dir(id)) // outside s.mu: no turn writes in it now
	// 2.
	s.mu.Lock()
	if s.open[id] > 1 {
		s.open[id]--
	} else {
		delete(s.open, id)
	}
	// 3.
	if err == nil {
		s.sizes[id] = size
		err = touch(s.dir(id))
	}
	s.mu.Unlock()
	s.fit(ctx, id) // 4.
	return err     // E1 when it is set
}

// Defaults of Store's limits.
const (
	defaultMaxSize  = 1 << 30
	defaultMaxTotal = 8 << 30
)

func (s *Store) maxTotal() int64 {
	if s.MaxTotal <= 0 {
		return defaultMaxTotal
	}
	return s.MaxTotal
}

// fit removes the copies released longest ago until the copies take at
// most MaxTotal: F-WS-04. Open copies count at the size they had when last
// measured. Each removal is an event on ctx's span, and a log line.
func (s *Store) fit(ctx context.Context, id string) {
	// 1.
	log := cmp.Or(s.Log, slog.Default())
	s.mu.Lock()
	entries, err := os.ReadDir(s.Cache)
	if err != nil {
		s.mu.Unlock()
		log.WarnContext(ctx, "workspace", "evict", err) // E1
		return
	}
	type copyInfo struct {
		id   string
		size int64
		used time.Time
	}
	var copies []copyInfo
	var total int64
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || !validID.MatchString(name) {
			continue
		}
		used, err := s.lastUsed(name)
		if err != nil {
			continue
		}
		size, ok := s.sizes[name]
		if !ok { // left by an earlier run of the runtime: measured once
			if size, err = dirSize(s.dir(name)); err != nil {
				continue
			}
			if s.sizes == nil {
				s.sizes, s.open = map[string]int64{}, map[string]int{}
			}
			s.sizes[name] = size
		}
		copies = append(copies, copyInfo{name, size, used})
		total += size
	}
	// 2.
	limit := s.maxTotal()
	slices.SortFunc(copies, func(a, b copyInfo) int { return a.used.Compare(b.used) })
	var aside []string
	for _, c := range copies {
		if total <= limit {
			break
		}
		if c.id == id || s.open[c.id] > 0 { // A1
			continue
		}
		p, err := s.moveAside(c.id)
		if err != nil {
			continue // E2
		}
		aside = append(aside, p)
		total -= c.size
		trace.SpanFromContext(ctx).AddEvent("workspace evicted", trace.WithAttributes(telemetry.WorkspaceLocalBytes.Int64(c.size)))
		log.InfoContext(ctx, "workspace evicted", "conversation", c.id, "bytes", c.size, "cache_bytes", total, "max_bytes", limit)
	}
	trace.SpanFromContext(ctx).SetAttributes(telemetry.WorkspaceCacheBytes.Int64(total))
	s.mu.Unlock()
	// 3.
	for _, p := range aside { // outside s.mu: a large tree takes a while
		if err := RemoveAll(p); err != nil {
			log.WarnContext(ctx, "workspace", "evict", err) // E2
		}
	}
}

// lastUsed is when a copy was last opened, released or saved. The
// caller holds s.mu.
func (s *Store) lastUsed(id string) (time.Time, error) {
	info, err := os.Stat(s.dir(id))
	if err != nil {
		return time.Time{}, err
	}
	last := info.ModTime()
	if tag, err := os.Stat(s.version(id)); err == nil && tag.ModTime().After(last) {
		last = tag.ModTime() // saved since it was opened
	}
	return last, nil
}

// moveAside takes a copy out of use, with its version file, by renaming
// it to a name Prune removes, and returns that name. Removing it is then
// the caller's, outside s.mu. The caller holds s.mu.
func (s *Store) moveAside(id string) (string, error) {
	_ = os.Remove(s.version(id))
	p := s.dir(id) + ".evict-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if err := os.Rename(s.dir(id), p); err != nil {
		return "", err
	}
	delete(s.sizes, id)
	return p, nil
}

// dirSize is the total size of the files under dir.
func dirSize(dir string) (int64, error) {
	var total int64
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err == nil {
			total += info.Size()
		}
		return err
	})
	return total, err
}

// counter counts the bytes read through it.
type counter struct {
	r io.Reader
	n int64
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// useLocal reports whether the local copy is version name, and if so
// takes it: it removes the version file and marks the copy as in use.
func (s *Store) useLocal(id, name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if local, err := os.ReadFile(s.version(id)); err != nil || string(local) != name {
		return false
	}
	if os.Remove(s.version(id)) != nil || touch(s.dir(id)) != nil {
		return false
	}
	s.markOpen(id)
	return true
}

// touch marks a directory as in use, for Prune.
func touch(dir string) error {
	now := time.Now()
	return os.Chtimes(dir, now, now)
}

// Save packs the workspace and PUTs it as version to, in a span of its
// own, and returns the size it put. Call it only when nothing is running
// in it anymore. It is F-WS-02.
func (s *Store) Save(ctx context.Context, id string, to Version) (_ int64, err error) {
	ctx, span := telemetry.Start(ctx, "save workspace")
	defer func() { telemetry.End(span, err) }()
	// 1.
	if !validID.MatchString(id) {
		return 0, fmt.Errorf("workspace: bad conversation id %q", id) // E1
	}
	// 2. · R-WS-05
	f, err := os.CreateTemp(s.Cache, id+".save-*.tar.zst")
	if err != nil {
		return 0, err // E3
	}
	defer func() { _ = f.Close(); _ = os.Remove(f.Name()) }()
	if err = Pack(s.dir(id), f, s.maxSize()); err != nil {
		return 0, err // E2, E3
	}
	size, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, err // E3
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return 0, err // E3
	}
	span.SetAttributes(telemetry.WorkspaceBytes.Int64(size))
	// 3.
	if err = fetch.Put(ctx, to.URL, f, size, "application/zstd"); err != nil {
		return 0, err // E4
	}
	// 4. · R-WS-01
	if werr := os.WriteFile(s.version(id), []byte(to.Name), 0o644); werr != nil {
		// A1: the version is put; the local copy has none, so the next
		// turn downloads it.
		_ = os.Remove(s.version(id))
		log := s.Log
		if log == nil {
			log = slog.Default()
		}
		log.WarnContext(ctx, "workspace: write the version file", "conversation", id, "error", werr)
	}
	return size, nil // 5.
}

func (s *Store) maxSize() int64 {
	if s.MaxSize <= 0 {
		return defaultMaxSize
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
// maxAge, and what restores and failed saves left behind. Saved versions
// are the caller's, and stay. A copy a turn has open is kept. It is
// F-WS-05.
func (s *Store) Prune(maxAge time.Duration) error {
	// 1.
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.Cache)
	if err != nil {
		return err // E1
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() {
			if id, ok := strings.CutSuffix(name, ".version"); ok {
				if _, err := os.Stat(s.dir(id)); err != nil {
					_ = os.Remove(s.version(id)) // 2.
				}
			} else if strings.Contains(name, ".save-") {
				if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > maxAge {
					_ = os.Remove(filepath.Join(s.Cache, name)) // 3.
				}
			}
			continue
		}
		if s.open[name] > 0 { // A1
			continue
		}
		last, err := s.lastUsed(name)
		if err != nil {
			continue
		}
		if time.Since(last) > maxAge {
			if validID.MatchString(name) {
				// 4.
				_ = s.drop(name) // E2: the next prune tries again
				delete(s.sizes, name)
			} else {
				_ = RemoveAll(filepath.Join(s.Cache, name)) // 5.
			}
		}
	}
	return nil
}

func (s *Store) drop(id string) error {
	_ = os.Remove(s.version(id)) // there is none unless the copy is a saved version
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
// ErrTooLarge once the tar, headers included, exceeds limit bytes, so a
// million empty files count too. It does not follow
// symlinks: they are stored as links, and files are opened through an
// [os.Root], so nothing outside dir is read (R-WS-04).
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
	tb := &tarBytes{w: zw, left: limit}
	tw := tar.NewWriter(tb)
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
		if info.Size() > tb.left { // before reading a file that cannot fit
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

// tarBytes passes the tar to w until left bytes are written, then fails
// with ErrTooLarge: headers count, so many small entries cannot get past
// a limit that file content alone would not reach.
type tarBytes struct {
	w    io.Writer
	left int64
}

func (t *tarBytes) Write(p []byte) (int, error) {
	if int64(len(p)) > t.left {
		return 0, ErrTooLarge
	}
	n, err := t.w.Write(p)
	t.left -= int64(n)
	return n, err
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
// created by an entry, can reach outside dir (R-WS-04).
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
