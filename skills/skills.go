// Package skills provides the skills a turn names. These are Agent Skills
// (https://agentskills.io/specification): each one is a directory with a
// SKILL.md, sent as a tar.zst bundle named by its sha256. A turn names
// its skills by digest. A Store gets a bundle it lacks once, from a URL
// the caller gives when the model loads the skill, checks its hash and
// its frontmatter, and keeps it unpacked on local disk; Place puts a copy
// in a turn's directory, which the sandbox mounts read-only.
package skills

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"go.opentelemetry.io/otel/trace"
	"go.yaml.in/yaml/v3"

	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/fetch"
	"github.com/den-agent/harness/telemetry"
	"github.com/den-agent/harness/workspace"
)

// Skill is a skill that has been unpacked and checked.
type Skill struct {
	Name        string // as the turn gives it, group:name for a skill in a group; Read gives SKILL.md's
	Description string
	Metadata    map[string]string
	Dir         string // the skill's directory on local disk, which holds SKILL.md
}

// Requires returns the commands the skill says it needs, taken from
// metadata.requires.
func (s Skill) Requires() []string {
	return strings.Fields(s.Metadata["requires"])
}

// When returns what the catalog in the system prompt shows for the skill:
// metadata.when, a short sentence on when to use it, or, for a skill
// without one, its description, on one line.
func (s Skill) When() string {
	if w := strings.TrimSpace(s.Metadata["when"]); w != "" {
		return strings.Join(strings.Fields(w), " ")
	}
	return strings.Join(strings.Fields(s.Description), " ")
}

// Ref is the skill as a turn names it, given its bundle's digest: what a
// caller keeps when it imports the bundle, F-SKILL-06's step 3.
func (s Skill) Ref(digest string) api.Skill {
	// 3.
	return api.Skill{Name: s.Name, Digest: digest, When: s.When(), Requires: s.Requires()}
}

// CatalogLine is the skill's line in the system prompt's catalog, without
// its "- ": its name, as the turn gives it, and When.
func (s Skill) CatalogLine() string { return CatalogLine(api.Skill{Name: s.Name, When: s.When()}) }

// CatalogBytes is what the skill's line takes of the catalog's budget
// (SKILLS_MAX_CATALOG_BYTES), its "- " and newline included.
func (s Skill) CatalogBytes() int { return CatalogBytes(api.Skill{Name: s.Name, When: s.When()}) }

// CatalogLine is a turn's skill's line in the system prompt's catalog,
// without its "- ": its name and its When, on one line.
func CatalogLine(r api.Skill) string {
	return r.Name + ": " + strings.Join(strings.Fields(r.When), " ")
}

// CatalogBytes is what a turn's skill's line takes of the catalog's
// budget, its "- " and newline included.
func CatalogBytes(r api.Skill) int { return len("- " + CatalogLine(r) + "\n") }

// MaxWhen is the most characters metadata.when may have.
const MaxWhen = 200

// maxDescription is the most characters a description may have, as the
// spec says. A turn's When, which may be a description, has the same cap.
const maxDescription = 1024

// maxCompatibility is the most characters a compatibility may have, as the
// spec says.
const maxCompatibility = 500

// The store's limits when a Store leaves them 0.
const (
	defaultMaxSize     = 256 << 20
	defaultMaxUnpacked = 1 << 30
	defaultMaxEntries  = 10000
	defaultMaxTotal    = 2 << 30
)

// maxPack is the most file content Bundle packs.
const maxPack = 256 << 20

// Store keeps bundles unpacked in Cache, one directory per digest. A turn
// names its skills by digest; one the store lacks is fetched from a URL
// the caller gives (Fetch). It is safe for two turns to open the same
// skill at the same time.
type Store struct {
	Cache string
	// Origins are where bundles may be fetched from, each a scheme and
	// host with an optional port (https://bucket.s3.us-east-1.amazonaws.com,
	// http://minio.storage.svc:9000). A URL elsewhere is refused before
	// anything is fetched. With none, no bundle can be fetched.
	Origins []string
	// Limits on a bundle. MaxSize is its size as fetched (0
	// means 256MB). MaxUnpacked is the total size of its files (0 means
	// 1GB). MaxEntries is the number of files, directories and links (0
	// means 10000). A bundle that exceeds any limit is refused and not
	// kept.
	MaxSize     int64
	MaxUnpacked int64
	MaxEntries  int
	// MaxTotal is how much the unpacked bundles may take together (0
	// means 2GB). When a new one takes them over it, the ones used longest
	// ago are removed, never the new one; the copies Place gave a running
	// turn stay until it ends.
	MaxTotal int64
	// Log receives a line for each bundle removed to make room. nil means
	// slog.Default().
	Log *slog.Logger

	mu    sync.Mutex       // between the use of a cached skill (Has, Open) and its removal
	sizes map[string]int64 // the unpacked size of each cached bundle, once measured; under mu
}

// ErrMissing means the store does not have a skill's bundle: it is
// fetched with Fetch.
var ErrMissing = errors.New("the bundle is not on this runtime")

// ErrTooLarge means a bundle is over the store's MaxSize.
var ErrTooLarge = errors.New("the bundle is too large")

// CheckLimits reports limits that cannot work together: F-SKILL-05's
// step 1.
func (s *Store) CheckLimits() error {
	// 1. · R-SKILL-08
	if unpacked, total := or(s.MaxUnpacked, defaultMaxUnpacked), or(s.MaxTotal, defaultMaxTotal); unpacked > total/2 {
		// E1
		return fmt.Errorf("a bundle may unpack to %dMB, over half of the cache's %dMB", unpacked>>20, total>>20)
	}
	return nil
}

var (
	digestForm = regexp.MustCompile(`^sha256:([0-9a-f]{64})$`)
	digestHex  = regexp.MustCompile(`^[0-9a-f]{64}$`) // a cached bundle's directory
	nameForm   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

// Check checks a turn's skill: its name, the form of its digest, its
// When and its Requires (F-SKILL-01's step 2). It returns what is wrong,
// or "" if nothing is.
func Check(r api.Skill) string {
	if problem := checkRef(r); problem != "" {
		return problem
	}
	when := strings.TrimSpace(r.When)
	switch {
	case when == "":
		return fmt.Sprintf("skill %s: when is empty: give its metadata.when, or its description when it has none", r.Name)
	case utf8.RuneCountInString(when) > maxDescription:
		return fmt.Sprintf("skill %s: when is over %d characters", r.Name, maxDescription)
	}
	for _, c := range r.Requires {
		if c == "" || strings.ContainsFunc(c, unicode.IsSpace) {
			return fmt.Sprintf("skill %s: requires: %q is not a command name", r.Name, c)
		}
	}
	return ""
}

// CheckURL checks that a URL to fetch a bundle from is at one of the
// store's origins. It returns what is wrong, or "" if nothing is.
func (s *Store) CheckURL(raw string) string {
	return fetch.Check(s.Origins, raw, "skills", "SKILLS_ORIGINS")
}

// Base returns the name a skill's SKILL.md gives, which is the turn's
// name without its group: "docx" for "office:docx".
func Base(name string) string {
	if _, base, ok := strings.Cut(name, ":"); ok {
		return base
	}
	return name
}

// Group returns the group of a turn's skill name, "office" for
// "office:docx", or "" for a name without one. A group keeps
// the names that a set of skills, such as a plugin's, use for each other.
func Group(name string) string {
	if group, _, ok := strings.Cut(name, ":"); ok {
		return group
	}
	return ""
}

// validName reports whether a turn's skill name is a name as the spec
// says, at most 64 lowercase letters, digits and single hyphens, or two of
// them joined by a colon: group:name.
func validName(name string) bool {
	one := func(s string) bool { return nameForm.MatchString(s) && len(s) <= 64 }
	if group, base, ok := strings.Cut(name, ":"); ok {
		return one(group) && one(base)
	}
	return one(name)
}

// checkRef checks a skill's name and the form of its digest.
func checkRef(r api.Skill) string {
	switch {
	case !validName(r.Name):
		return fmt.Sprintf("skill name %q: want at most 64 lowercase letters, digits and single hyphens, as the spec says, or group:name, two of them joined by a colon", r.Name)
	case !digestForm.MatchString(r.Digest):
		return fmt.Sprintf("skill %s: digest %q: want sha256:<64 hex digits>", r.Name, r.Digest)
	default:
		return ""
	}
}

// MaxBundle is the largest bundle Put takes.
func (s *Store) MaxBundle() int64 { return or(s.MaxSize, defaultMaxSize) }

// Has reports whether the store has the bundle of a digest. It counts as a
// use (R-SKILL-06).
func (s *Store) Has(digest string) bool {
	m := digestForm.FindStringSubmatch(digest)
	if len(m) != 2 {
		return false
	}
	dir := filepath.Join(s.Cache, m[1])
	s.mu.Lock()
	defer s.mu.Unlock()
	return isDir(dir) && touch(dir) == nil
}

// Open returns the skill a turn names. It fails with ErrMissing if the
// store does not have the bundle.
func (s *Store) Open(r api.Skill) (Skill, error) {
	if problem := checkRef(r); problem != "" {
		return Skill{}, errors.New(problem)
	}
	dir := filepath.Join(s.Cache, digestForm.FindStringSubmatch(r.Digest)[1])
	s.mu.Lock()
	err := touch(dir)
	s.mu.Unlock()
	if errors.Is(err, fs.ErrNotExist) {
		return Skill{}, fmt.Errorf("skill %s: %w", r.Name, ErrMissing)
	}
	if err != nil {
		return Skill{}, err
	}
	sk, err := Read(dir)
	if err != nil {
		return Skill{}, fmt.Errorf("skill %s: %w", r.Name, err)
	}
	if sk.Name != Base(r.Name) {
		return Skill{}, fmt.Errorf("skill %s: its SKILL.md names it %q", r.Name, sk.Name)
	}
	sk.Name = r.Name
	return sk, nil
}

// Fetch gets a skill's bundle from rawURL and keeps it, as Put does, in a
// span of its own. The skill must have passed Check, and the URL
// CheckURL. Its errors name the URL without its query (R-SKILL-11).
func (s *Store) Fetch(ctx context.Context, r api.Skill, rawURL string) (err error) {
	ctx, span := telemetry.Start(ctx, "fetch skill", telemetry.SkillName.String(r.Name), telemetry.SkillDigest.String(r.Digest))
	defer func() { telemetry.End(span, err) }()
	body, err := fetch.Get(ctx, rawURL)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	if err = s.Put(ctx, r.Digest, body); err != nil {
		return fmt.Errorf("fetch %s: %w", fetch.Shown(rawURL), err)
	}
	return nil
}

// Put reads a bundle (a tar.zst of the skill's directory, as Bundle
// writes it), checks that its sha256 is digest and that it holds a valid
// SKILL.md, and keeps it unpacked: F-SKILL-04. Putting a bundle the store
// has is a no-op. The sizes go on ctx's span.
func (s *Store) Put(ctx context.Context, digest string, body io.Reader) error {
	m := digestForm.FindStringSubmatch(digest)
	if m == nil {
		return fmt.Errorf("digest %q: want sha256:<64 hex digits>", digest)
	}
	if isDir(filepath.Join(s.Cache, m[1])) {
		return nil // A1
	}
	return s.keep(ctx, m[1], body, skillBundle)
}

// skillBundle returns the root of an unpacked skill bundle, checked: its
// directory or its one top-level directory, with a valid SKILL.md.
func skillBundle(unpacked string) (string, error) {
	root, err := skillRoot(unpacked)
	if err != nil {
		return "", err
	}
	_, err = Read(root)
	return root, err
}

// FetchBundle gets a bundle that is not one skill's, such as a plugin's,
// from rawURL and keeps it under its digest, as Fetch does a skill's,
// within the same limits and cache: F-SKILL-04. check is given the
// unpacked bundle and says what is wrong with it; a bundle it refuses is
// not kept. Fetching a bundle the store has is a no-op. The caller's span
// is the fetch's; the URL must have passed CheckURL.
func (s *Store) FetchBundle(ctx context.Context, digest, rawURL string, check func(dir string) error) error {
	m := digestForm.FindStringSubmatch(digest)
	if m == nil {
		return fmt.Errorf("digest %q: want sha256:<64 hex digits>", digest)
	}
	if isDir(filepath.Join(s.Cache, m[1])) {
		return nil // A1
	}
	body, err := fetch.Get(ctx, rawURL)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	if err = s.keep(ctx, m[1], body, func(dir string) (string, error) { return dir, check(dir) }); err != nil {
		return fmt.Errorf("fetch %s: %w", fetch.Shown(rawURL), err)
	}
	return nil
}

// BundleDir returns the directory of the store's unpacked bundle of a
// digest, or ErrMissing. It counts as a use, as Open does.
func (s *Store) BundleDir(digest string) (string, error) {
	m := digestForm.FindStringSubmatch(digest)
	if m == nil {
		return "", fmt.Errorf("digest %q: want sha256:<64 hex digits>", digest)
	}
	dir := filepath.Join(s.Cache, m[1])
	s.mu.Lock()
	err := touch(dir)
	s.mu.Unlock()
	if errors.Is(err, fs.ErrNotExist) {
		return "", ErrMissing
	}
	return dir, err
}

// keep keeps a bundle whose sha256 in hex must be want: F-SKILL-04's
// steps 1 to 5. rootOf finds the unpacked bundle's root and checks it.
// Its sizes go on ctx's span.
func (s *Store) keep(ctx context.Context, want string, body io.Reader, rootOf func(unpacked string) (string, error)) error {
	// 1.
	limit := s.MaxBundle()
	if err := os.MkdirAll(s.Cache, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Cache, "bundle.put-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	defer func() { _ = tmp.Close() }()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(body, limit+1))
	if err != nil {
		return fmt.Errorf("read the bundle: %w", err)
	}
	if n > limit {
		return fmt.Errorf("%w: over %dMB", ErrTooLarge, limit>>20) // E1
	}
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(telemetry.BundleBytes.Int64(n))
	// 2. · R-SKILL-10
	sum := hex.EncodeToString(h.Sum(nil))
	if sum != want {
		return fmt.Errorf("the bundle's sha256 is %s, not the digest", sum) // E2
	}
	dir := filepath.Join(s.Cache, sum)
	if isDir(dir) {
		return nil // A1
	}
	if _, err = tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	unpacked, err := os.MkdirTemp(s.Cache, sum+".unpack-")
	if err != nil {
		return err
	}
	defer func() { _ = workspace.RemoveAll(unpacked) }()
	// 3.
	if err = workspace.Extract(tmp, unpacked, workspace.Limits{Bytes: or(s.MaxUnpacked, defaultMaxUnpacked), Entries: or(s.MaxEntries, defaultMaxEntries)}); err != nil {
		return fmt.Errorf("unpack: %w", err) // E3
	}
	// 4.
	root, err := rootOf(unpacked)
	if err != nil {
		return err // E4
	}
	// 5.
	size, err := dirSize(root) // measured here, outside the lock fit takes
	if err != nil {
		return err
	}
	span.SetAttributes(telemetry.UnpackedBytes.Int64(size))
	if err = touch(root); err != nil { // before it is in place, so it is never first in line for eviction
		return err
	}
	if err = os.Rename(root, dir); err != nil && !isDir(dir) { // A2
		return err
	}
	s.fit(ctx, sum, size)
	return nil
}

// fit removes the bundles used longest ago until the cache is within
// MaxTotal, sparing the one just kept, sum, of the given size: F-SKILL-04's
// step 6. A bundle never changes, so each one's size is measured once.
// Each removal is an event on ctx's span, and a log line. What fails is
// logged, and never fails the fetch.
func (s *Store) fit(ctx context.Context, sum string, size int64) {
	// 6. · R-SKILL-06
	s.mu.Lock()
	defer s.mu.Unlock()
	log := cmp.Or(s.Log, slog.Default())
	if s.sizes == nil {
		s.sizes = map[string]int64{}
	}
	s.sizes[sum] = size
	entries, err := os.ReadDir(s.Cache)
	if err != nil {
		log.WarnContext(ctx, "skill cache: read it to fit its cap", "error", err) // A3
		return
	}
	type copyInfo struct {
		name string
		size int64
		used time.Time
	}
	var copies []copyInfo
	var total int64
	for _, e := range entries {
		if !digestHex.MatchString(e.Name()) || !e.IsDir() {
			continue
		}
		p := filepath.Join(s.Cache, e.Name())
		info, err := os.Lstat(p)
		if err != nil {
			continue
		}
		size, ok := s.sizes[e.Name()]
		if !ok {
			if size, err = dirSize(p); err != nil {
				log.WarnContext(ctx, "skill cache: measure a bundle", "digest", "sha256:"+e.Name(), "error", err) // A3
				continue
			}
			s.sizes[e.Name()] = size
		}
		copies = append(copies, copyInfo{e.Name(), size, info.ModTime()})
		total += size
	}
	limit := or(s.MaxTotal, defaultMaxTotal)
	slices.SortFunc(copies, func(a, b copyInfo) int { return a.used.Compare(b.used) })
	for _, c := range copies {
		if total <= limit {
			break
		}
		if c.name == sum {
			continue
		}
		if err := s.remove(c.name); err != nil {
			log.WarnContext(ctx, "skill cache: remove a bundle", "digest", "sha256:"+c.name, "error", err) // A3
			continue
		}
		total -= c.size
		trace.SpanFromContext(ctx).AddEvent("skill evicted", trace.WithAttributes(telemetry.SkillDigest.String("sha256:"+c.name), telemetry.UnpackedBytes.Int64(c.size)))
		log.InfoContext(ctx, "skill evicted", "digest", "sha256:"+c.name, "bytes", c.size, "cache_bytes", total, "max_bytes", limit, "for", "sha256:"+sum)
	}
}

// remove removes a cached copy, moved aside first (R-SKILL-07). The
// caller holds s.mu.
func (s *Store) remove(name string) error {
	p := filepath.Join(s.Cache, name)
	aside := p + ".prune-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if err := os.Rename(p, aside); err != nil {
		return err
	}
	delete(s.sizes, name)
	return workspace.RemoveAll(aside)
}

// TurnDir makes a directory for a turn's skills, which the sandbox mounts
// read-only at /skills and Place fills as the model loads them. It is in
// the cache, on the cache's file system, so Place links files instead of
// copying them. The caller removes it when the turn ends; Sweep removes
// one that a killed runtime left.
func (s *Store) TurnDir() (string, error) {
	if err := os.MkdirAll(s.Cache, 0o755); err != nil {
		return "", err
	}
	return os.MkdirTemp(s.Cache, "turn-")
}

// Place puts a copy of an opened skill in a turn's directory, at dir/rel.
// Its files are hard links to the cache's, or copies on a file system
// that cannot link them (R-SKILL-07); links stay links (R-SKILL-09). The
// copy appears whole, or not at all. Placing a skill that is there
// already is a no-op.
func Place(sk Skill, dir, rel string) error { return PlaceDir(sk.Dir, dir, rel) }

// PlaceDir is Place for any unpacked bundle of the store, such as a
// plugin's: src is its directory (BundleDir).
func PlaceDir(src, dir, rel string) error {
	dst := filepath.Join(dir, filepath.FromSlash(rel))
	if isDir(dst) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(dir, ".place-")
	if err != nil {
		return err
	}
	defer func() { _ = workspace.RemoveAll(tmp) }()
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil || rel == "." {
			return err
		}
		to := filepath.Join(tmp, rel)
		switch {
		case d.IsDir():
			return os.Mkdir(to, 0o755)
		case d.Type()&fs.ModeSymlink != 0: // R-SKILL-09
			target, lerr := os.Readlink(path)
			if lerr != nil {
				return lerr
			}
			return os.Symlink(target, to) //nolint:gosec // the cache is the runtime's own, which only keep writes; the sandbox sees it read-only
		case d.Type().IsRegular():
			if os.Link(path, to) == nil { //nolint:gosec // the cache is the runtime's own, as above
				return nil
			}
			return copyFile(path, to)
		default: // a bundle unpacks to nothing else
			return nil
		}
	})
	if err != nil {
		return err
	}
	if err = os.Chmod(tmp, 0o755); err != nil {
		return err
	}
	if err = os.Rename(tmp, dst); err != nil && !isDir(dst) {
		return err
	}
	return nil
}

// copyFile copies a regular file with its mode.
func copyFile(from, to string) error {
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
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

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// touch marks a directory as just used, for the eviction order.
func touch(dir string) error {
	now := time.Now()
	return os.Chtimes(dir, now, now)
}

// Sweep readies the cache for startup, before any runs: F-SKILL-05's
// steps 2 and 3. It creates the cache, removes what fetches, removals and
// turns that did not finish left behind, and checks the runtime can write
// in it.
func (s *Store) Sweep() error {
	// 2.
	if err := os.MkdirAll(s.Cache, 0o755); err != nil {
		return err // E2
	}
	entries, err := os.ReadDir(s.Cache)
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		if !digestHex.MatchString(e.Name()) {
			errs = append(errs, workspace.RemoveAll(filepath.Join(s.Cache, e.Name())))
		}
	}
	if err = errors.Join(errs...); err != nil {
		return err // E2
	}
	// 3.
	probe, err := os.CreateTemp(s.Cache, "bundle.put-")
	if err != nil {
		return err // E3
	}
	_ = probe.Close()
	return os.Remove(probe.Name())
}

// or returns v, or def if v is not greater than 0.
func or[T ~int | ~int64](v, def T) T {
	if v > 0 {
		return v
	}
	return def
}

// skillRoot returns the directory in an unpacked bundle that holds
// SKILL.md. That is either the bundle's root or its single top-level
// directory.
func skillRoot(dir string) (string, error) {
	if isFile(filepath.Join(dir, "SKILL.md")) {
		return dir, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	if len(entries) == 1 && entries[0].IsDir() {
		sub := filepath.Join(dir, entries[0].Name())
		if isFile(filepath.Join(sub, "SKILL.md")) {
			return sub, nil
		}
	}
	return "", errors.New("bundle has no SKILL.md at its root or in its one top-level directory")
}

// isFile reports whether path is a regular file itself, not a link to one
// (R-SKILL-09).
func isFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

// maxSkillFile is the most of SKILL.md that is read.
const maxSkillFile = 1 << 20

// Read reads and checks the frontmatter of dir/SKILL.md: F-SKILL-06's
// step 1, and the check of every SKILL.md den reads.
func Read(dir string) (Skill, error) {
	// 1.
	path := filepath.Join(dir, "SKILL.md")
	if !isFile(path) {
		return Skill{}, errors.New("SKILL.md is not a file") // E1
	}
	f, err := os.Open(path)
	if err != nil {
		return Skill{}, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxSkillFile+1))
	if err != nil {
		return Skill{}, err
	}
	if len(data) > maxSkillFile {
		return Skill{}, fmt.Errorf("SKILL.md is over %dKB", maxSkillFile>>10)
	}
	front, err := frontmatter(data)
	if err != nil {
		return Skill{}, err
	}
	var v struct {
		Name          string            `yaml:"name"`
		Description   string            `yaml:"description"`
		Compatibility string            `yaml:"compatibility"`
		Metadata      map[string]string `yaml:"metadata"`
	}
	if err := yaml.Unmarshal(front, &v); err != nil {
		return Skill{}, fmt.Errorf("SKILL.md frontmatter: %w", err)
	}
	v.Description = strings.TrimSpace(v.Description)
	switch {
	// E1
	case !nameForm.MatchString(v.Name) || utf8.RuneCountInString(v.Name) > 64:
		return Skill{}, fmt.Errorf("SKILL.md: name %q: want at most 64 lowercase letters, digits and single hyphens", v.Name)
	case v.Description == "":
		return Skill{}, errors.New("SKILL.md: description is empty")
	case utf8.RuneCountInString(v.Description) > maxDescription:
		return Skill{}, errors.New("SKILL.md: description is over 1024 characters")
	case utf8.RuneCountInString(v.Compatibility) > maxCompatibility:
		return Skill{}, errors.New("SKILL.md: compatibility is over 500 characters")
	case utf8.RuneCountInString(strings.TrimSpace(v.Metadata["when"])) > MaxWhen:
		return Skill{}, fmt.Errorf("SKILL.md: metadata.when is over %d characters", MaxWhen)
	}
	return Skill{Name: v.Name, Description: v.Description, Metadata: v.Metadata, Dir: dir}, nil
}

// frontmatter returns the YAML between a file's first two --- lines.
func frontmatter(data []byte) ([]byte, error) {
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	rest, ok := bytes.CutPrefix(data, []byte("---\n"))
	if !ok {
		return nil, errors.New("SKILL.md does not start with a --- line of YAML frontmatter")
	}
	if bytes.HasPrefix(rest, []byte("---\n")) {
		return nil, nil
	}
	front, _, ok := bytes.Cut(rest, []byte("\n---\n"))
	if !ok {
		if front, ok = bytes.CutSuffix(rest, []byte("\n---")); !ok {
			return nil, errors.New("SKILL.md's frontmatter has no closing --- line")
		}
	}
	return front, nil
}

// Bundle packs a skill's directory into a bundle, writes it to w, and
// returns its digest: F-SKILL-06's step 2. Callers use it to create
// bundles. The same files give the same digest, whatever their times,
// owners and umask (R-SKILL-10).
func Bundle(dir string, w io.Writer) (string, error) {
	if _, err := Read(dir); err != nil {
		return "", err
	}
	// 2.
	h := sha256.New()
	if err := workspace.PackStable(dir, io.MultiWriter(w, h), maxPack); err != nil {
		return "", err // E2
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}
