// Command pack-skills packs a directory of skills the way the runtime
// fetches them: one bundle per skill, named by its digest, and a manifest
// a caller reads to name the skills on a turn and to serve each bundle.
//
//	pack-skills <skills-dir> <out-dir>
//
//	<out-dir>/<hex>.tar.zst
//	<out-dir>/manifest.json   [{name, digest, when, requires?, bytes}]
//
// It is for a caller not written in Go, which cannot use package skills.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/den-agent/den/api"
	"github.com/den-agent/den/skills"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) != 2 {
		_, _ = fmt.Fprintln(stderr, "usage: pack-skills <skills-dir> <out-dir>")
		return 2
	}
	list, err := pack(args[0], args[1])
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "pack-skills:", err)
		return 1
	}
	for _, e := range list {
		_, _ = fmt.Fprintf(stdout, "%s  %s  %dKB\n", e.Name, e.Digest, (e.Bytes+1023)>>10)
	}
	return 0
}

// entry is one skill of the manifest: what a turn sends for it, and its
// bundle's size.
type entry struct {
	api.Skill

	Bytes int64 `json:"bytes"`
}

// pack is F-SKILL-06's A1: it packs every skill directory in dir into
// out, and writes the manifest last, so a manifest never names a bundle
// that is not there. It removes nothing from out: a bundle an earlier run
// left is still the one its digest names.
func pack(dir, out string) ([]entry, error) {
	// A1
	dirs, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(out, 0o755); err != nil { //nolint:gosec // the paths are the ones the command was given
		return nil, err
	}
	list := []entry{}
	from := map[string]string{} // the directory of each name
	for _, d := range dirs {
		path := filepath.Join(dir, d.Name())
		if info, serr := os.Stat(path); serr != nil || !info.IsDir() || strings.HasPrefix(d.Name(), ".") { //nolint:gosec // as above
			continue
		}
		e, perr := packOne(path, out)
		if perr != nil {
			return nil, fmt.Errorf("%s: %w", d.Name(), perr)
		}
		if other, ok := from[e.Name]; ok { // E3
			return nil, fmt.Errorf("%s: its skill is named %s, as %s's is", d.Name(), e.Name, other)
		}
		from[e.Name] = d.Name()
		list = append(list, e)
	}
	if len(list) == 0 { // E3
		return nil, errors.New("no skill directory in " + dir)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err = enc.Encode(list); err != nil {
		return nil, err
	}
	_, err = put(out, func(w io.Writer) (string, error) {
		_, werr := w.Write(b.Bytes())
		return "manifest.json", werr
	})
	return list, err
}

// packOne packs the skill in dir into out.
func packOne(dir, out string) (entry, error) {
	sk, err := skills.Read(dir)
	if err != nil {
		return entry{}, err
	}
	var digest string
	size, err := put(out, func(w io.Writer) (string, error) {
		d, berr := skills.Bundle(dir, w)
		digest = d
		return strings.TrimPrefix(d, "sha256:") + ".tar.zst", berr
	})
	if err != nil {
		return entry{}, err
	}
	return entry{Skill: sk.Ref(digest), Bytes: size}, nil
}

// put writes a file in dir under the name write returns, which it has
// only once whole, and returns its size.
func put(dir string, write func(io.Writer) (string, error)) (int64, error) {
	f, err := os.CreateTemp(dir, ".partial-")
	if err != nil {
		return 0, err
	}
	defer func() { _ = os.Remove(f.Name()) }() //nolint:gosec // as above; gone already once renamed
	name, err := write(f)
	info, serr := f.Stat()
	if err = errors.Join(err, serr, f.Chmod(0o644), f.Close()); err != nil {
		return 0, err
	}
	return info.Size(), os.Rename(f.Name(), filepath.Join(dir, name)) //nolint:gosec // as above
}
