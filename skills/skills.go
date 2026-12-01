// Package skills provides the skills a turn names. These are Agent Skills
// (https://agentskills.io/specification): each one is a directory with a
// SKILL.md, sent as a tar.zst bundle named by its sha256. A Store fetches
// each bundle once, checks its hash and its frontmatter, and keeps it
// unpacked on local disk for the sandbox to mount read-only.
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
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/minio/minio-go/v7"
	"go.yaml.in/yaml/v3"

	"github.com/den-agent/harness/workspace"
)

// Ref is how a turn names a skill.
type Ref struct {
	Name   string `json:"name"`
	Digest string `json:"digest"` // sha256:<hex> of the bundle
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

// Fetch opens the bundle whose sha256, in hex, is sum.
type Fetch func(ctx context.Context, sum string) (io.ReadCloser, error)

// Store fetches bundles and keeps them unpacked in Cache, one directory per
// digest. It is safe for two turns to open the same skill at the same
// time.
type Store struct {
	Fetch Fetch
	Cache string
	// Limits on a bundle, which may come from the web. MaxSize is its size
	// as fetched (0 means 256MB). MaxUnpacked is the total size of its
	// files (0 means 1GB). MaxEntries is the number of files, directories
	// and links (0 means 10000). A bundle that exceeds any limit fails and
	// is not cached.
	MaxSize     int64
	MaxUnpacked int64
	MaxEntries  int
}

// S3 fetches <hex>.tar.zst from a bucket.
func S3(client *minio.Client, bucket string) Fetch {
	return func(ctx context.Context, sum string) (io.ReadCloser, error) {
		obj, err := client.GetObject(ctx, bucket, sum+".tar.zst", minio.GetObjectOptions{})
		if err != nil {
			return nil, err
		}
		// GetObject is lazy, so call Stat to report a missing object
		// here.
		if _, err := obj.Stat(); err != nil {
			_ = obj.Close()
			return nil, err
		}
		return obj, nil
	}
}

// Dir fetches <hex>.tar.zst from a local directory.
func Dir(dir string) Fetch {
	return func(_ context.Context, sum string) (io.ReadCloser, error) {
		return os.Open(filepath.Join(dir, sum+".tar.zst"))
	}
}

var (
	digestForm = regexp.MustCompile(`^sha256:([0-9a-f]{64})$`)
	nameForm   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

// CheckRef checks the form of a ref before anything is fetched. It
// returns what is wrong, or "" if nothing is.
func CheckRef(r Ref) string {
	switch {
	case !nameForm.MatchString(r.Name) || len(r.Name) > 64:
		return fmt.Sprintf("skill name %q: want at most 64 lowercase letters, digits and single hyphens, as the spec says", r.Name)
	case !digestForm.MatchString(r.Digest):
		return fmt.Sprintf("skill %s: digest %q: want sha256:<64 hex digits>", r.Name, r.Digest)
	}
	return ""
}

// Open returns the skill a ref names. It fetches the bundle the first time
// the skill is opened.
func (s *Store) Open(ctx context.Context, r Ref) (Skill, error) {
	if problem := CheckRef(r); problem != "" {
		return Skill{}, errors.New(problem)
	}
	sum := digestForm.FindStringSubmatch(r.Digest)[1]
	dir := filepath.Join(s.Cache, sum)
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		if err = s.fetch(ctx, sum, dir); err != nil {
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
func (s *Store) fetch(ctx context.Context, sum, dir string) error {
	limit := or(s.MaxSize, 256<<20)
	if err := os.MkdirAll(s.Cache, 0o755); err != nil {
		return err
	}
	rc, err := s.Fetch(ctx, sum)
	if err != nil {
		return fmt.Errorf("fetch: %w", err)
	}
	defer func() { _ = rc.Close() }()
	tmp, err := os.CreateTemp(s.Cache, sum+".fetch-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	defer func() { _ = tmp.Close() }()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(rc, limit+1))
	if err != nil {
		return fmt.Errorf("fetch: %w", err)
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
	defer func() { _ = os.RemoveAll(unpacked) }()
	if err = workspace.Extract(tmp, unpacked, workspace.Limits{Bytes: or(s.MaxUnpacked, 1<<30), Entries: or(s.MaxEntries, 10000)}); err != nil {
		return fmt.Errorf("unpack: %w", err)
	}
	root, err := skillRoot(unpacked)
	if err != nil {
		return err
	}
	if _, err := Read(root); err != nil {
		return err
	}
	// Another turn may have unpacked the same digest in the meantime. Its
	// copy is identical, so that is fine.
	if err := os.Rename(root, dir); err != nil {
		if _, serr := os.Stat(dir); serr == nil {
			return nil
		}
		return err
	}
	return nil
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
// returns its digest. Callers use it to create bundles.
func Bundle(dir string, w io.Writer) (string, error) {
	if _, err := Read(dir); err != nil {
		return "", err
	}
	h := sha256.New()
	if err := workspace.Pack(dir, io.MultiWriter(w, h), 256<<20); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}
