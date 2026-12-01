// Package skills provides the skills a turn names. These are Agent Skills
// (https://agentskills.io/specification): each one is a directory with a
// SKILL.md, sent as a tar.zst bundle named by its sha256. A turn gives
// each bundle's URL; a Store fetches it once, checks its hash and its
// frontmatter, and keeps it unpacked on local disk for the sandbox to
// mount read-only.
package skills

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/den-agent/harness/workspace"
)

// Ref is how a turn names a skill.
type Ref struct {
	Name   string `json:"name"`
	Digest string `json:"digest"` // sha256:<hex> of the bundle
	// URL is where the bundle can be fetched, such as a presigned GET on
	// the caller's bucket. It is used only when the digest is not cached,
	// and its origin must be one of the store's Origins. The digest, not
	// the URL, says which bundle it is: one whose sha256 differs fails.
	URL string `json:"url"`
}

// Skill is a skill that has been unpacked and checked.
type Skill struct {
	Name        string
	Description string
	Metadata    map[string]string
	Dir         string // the skill's directory on local disk, which holds SKILL.md
}

// Requires returns the commands the skill says it needs, taken from
// metadata.den-requires.
func (s Skill) Requires() []string {
	return strings.Fields(s.Metadata["den-requires"])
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

// MaxWhen is the most characters metadata.when may have.
const MaxWhen = 200

// Store fetches bundles from the URLs that refs give and keeps them
// unpacked in Cache, one directory per digest. It is safe for two turns to
// open the same skill at the same time.
type Store struct {
	Cache string
	// Origins are where bundles may be fetched from, each a scheme and
	// host with an optional port (https://s3.example.com,
	// http://minio.storage.svc:9000). The runtime fetches what a turn
	// names, from inside the cluster, so a URL elsewhere is refused before
	// the turn starts. With none, every ref is refused.
	Origins []string
	// Limits on a bundle, which may come from the web. MaxSize is its size
	// as fetched (0 means 256MB). MaxUnpacked is the total size of its
	// files (0 means 1GB). MaxEntries is the number of files, directories
	// and links (0 means 10000). A bundle that exceeds any limit fails and
	// is not cached.
	MaxSize     int64
	MaxUnpacked int64
	MaxEntries  int

	mu sync.Mutex // between Open's use of a cached skill and Prune
}

// client fetches bundles. It follows no redirects, so a URL cannot lead
// it to an origin that is not allowed; how long a fetch may take is the
// turn's.
var client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

var (
	digestForm = regexp.MustCompile(`^sha256:([0-9a-f]{64})$`)
	nameForm   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

// Check checks a ref before anything is fetched: its name, its digest,
// and that its URL is at one of the store's origins. It returns what is
// wrong, or "" if nothing is.
func (s *Store) Check(r Ref) string {
	switch {
	case !nameForm.MatchString(r.Name) || len(r.Name) > 64:
		return fmt.Sprintf("skill name %q: want at most 64 lowercase letters, digits and single hyphens, as the spec says", r.Name)
	case !digestForm.MatchString(r.Digest):
		return fmt.Sprintf("skill %s: digest %q: want sha256:<64 hex digits>", r.Name, r.Digest)
	}
	u, err := url.Parse(r.URL)
	if err != nil || r.URL == "" || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Sprintf("skill %s: url: want an http or https URL with a host and no user", r.Name)
	}
	origin := strings.ToLower(u.Scheme + "://" + u.Host)
	for _, o := range s.Origins {
		if strings.ToLower(strings.TrimSuffix(o, "/")) == origin {
			return ""
		}
	}
	return fmt.Sprintf("skill %s: url: %s is not an origin this runtime fetches skills from", r.Name, origin)
}

// Open returns the skill a ref names. It fetches the bundle the first time
// the skill is opened.
func (s *Store) Open(ctx context.Context, r Ref) (Skill, error) {
	if problem := s.Check(r); problem != "" {
		return Skill{}, errors.New(problem)
	}
	sum := digestForm.FindStringSubmatch(r.Digest)[1]
	dir := filepath.Join(s.Cache, sum)
	// The touch tells Prune the copy is in use.
	s.mu.Lock()
	err := touch(dir)
	s.mu.Unlock()
	if errors.Is(err, fs.ErrNotExist) {
		if err = s.fetch(ctx, sum, r.URL, dir); err != nil {
			return Skill{}, fmt.Errorf("skill %s: %w", r.Name, err)
		}
	} else if err != nil {
		return Skill{}, err
	}
	sk, err := Read(dir)
	if err != nil {
		return Skill{}, fmt.Errorf("skill %s: %w", r.Name, err)
	}
	if sk.Name != r.Name {
		return Skill{}, fmt.Errorf("skill %s: its SKILL.md names it %q", r.Name, sk.Name)
	}
	return sk, nil
}

// fetch downloads the bundle, checks its hash, and unpacks it into dir.
func (s *Store) fetch(ctx context.Context, sum, rawURL, dir string) error {
	limit := or(s.MaxSize, 256<<20)
	if err := os.MkdirAll(s.Cache, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Cache, sum+".fetch-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	defer func() { _ = tmp.Close() }()
	h := sha256.New()
	n, err := download(ctx, rawURL, io.MultiWriter(tmp, h), limit+1)
	if err != nil {
		return err
	}
	if n > limit {
		return fmt.Errorf("bundle is over %dMB", limit>>20)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		return fmt.Errorf("bundle's sha256 is %s, not the digest", got)
	}
	if _, err = tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	unpacked, err := os.MkdirTemp(s.Cache, sum+".unpack-")
	if err != nil {
		return err
	}
	defer func() { _ = workspace.RemoveAll(unpacked) }()
	if err = workspace.Extract(tmp, unpacked, workspace.Limits{Bytes: or(s.MaxUnpacked, 1<<30), Entries: or(s.MaxEntries, 10000)}); err != nil {
		return fmt.Errorf("unpack: %w", err)
	}
	root, err := skillRoot(unpacked)
	if err != nil {
		return err
	}
	if _, err = Read(root); err != nil {
		return err
	}
	// Touched before it is in place, so Prune never sees it old.
	if err = touch(root); err != nil {
		return err
	}
	// Another turn may have unpacked the same digest in the meantime. Its
	// copy is identical, so that is fine.
	if err = os.Rename(root, dir); err != nil {
		if _, serr := os.Stat(dir); serr == nil {
			return nil
		}
		return err
	}
	return nil
}

// download writes at most limit bytes of the body at rawURL to w. Its
// errors name the URL without its query, which holds a presigned URL's
// signature.
func download(ctx context.Context, rawURL string, w io.Writer, limit int64) (int64, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return 0, err
	}
	shown := u.Scheme + "://" + u.Host + u.EscapedPath()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return 0, fmt.Errorf("fetch %s: %w", shown, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err
		}
		return 0, fmt.Errorf("fetch %s: %w", shown, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("fetch %s: %s", shown, resp.Status)
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, limit))
	if err != nil {
		return n, fmt.Errorf("fetch %s: %w", shown, err)
	}
	return n, nil
}

// touch marks a directory as in use, for Prune.
func touch(dir string) error {
	now := time.Now()
	return os.Chtimes(dir, now, now)
}

// Prune removes the cached skills that no turn has opened for maxAge, and
// what fetches that did not finish left behind. maxAge must be longer
// than a turn. A skill that is removed is fetched again when a turn names
// it.
func (s *Store) Prune(maxAge time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.Cache)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		p := filepath.Join(s.Cache, e.Name())
		info, err := os.Lstat(p)
		if err != nil || time.Since(info.ModTime()) <= maxAge {
			continue
		}
		// A copy is moved aside first, so a removal that fails half way
		// never leaves a broken copy that Open would use.
		if len(e.Name()) == 64 {
			aside := p + ".prune-" + strconv.FormatInt(time.Now().UnixNano(), 36)
			if err = os.Rename(p, aside); err != nil {
				errs = append(errs, err)
				continue
			}
			p = aside
		}
		errs = append(errs, workspace.RemoveAll(p))
	}
	return errors.Join(errs...)
}

// or returns v, or def if v is not greater than 0.
func or[T int | int64](v, def T) T {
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

// isFile reports whether path is a regular file itself, not a link to one:
// a bundle's links are followed only in the sandbox, never by the runtime.
func isFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

// maxSkillFile is the most of SKILL.md that is read.
const maxSkillFile = 1 << 20

// Read reads and checks the frontmatter of dir/SKILL.md.
func Read(dir string) (Skill, error) {
	path := filepath.Join(dir, "SKILL.md")
	if !isFile(path) {
		return Skill{}, errors.New("SKILL.md is not a file")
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
	case !nameForm.MatchString(v.Name) || utf8.RuneCountInString(v.Name) > 64:
		return Skill{}, fmt.Errorf("SKILL.md: name %q: want at most 64 lowercase letters, digits and single hyphens", v.Name)
	case v.Description == "":
		return Skill{}, errors.New("SKILL.md: description is empty")
	case utf8.RuneCountInString(v.Description) > 1024:
		return Skill{}, errors.New("SKILL.md: description is over 1024 characters")
	case utf8.RuneCountInString(v.Compatibility) > 500:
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
// returns its digest. Callers use it to create bundles. The same files
// give the same digest, whatever their times, owners and umask, so a
// caller can tell an import that changed nothing by it.
func Bundle(dir string, w io.Writer) (string, error) {
	if _, err := Read(dir); err != nil {
		return "", err
	}
	h := sha256.New()
	if err := workspace.PackStable(dir, io.MultiWriter(w, h), 256<<20); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}
