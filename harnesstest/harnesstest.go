// Package harnesstest writes and checks the golden files of the text a
// package shows the model, which name the harness's version (package
// harness).
package harnesstest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Shown is the texts a package shows the model, each under the call that
// made it, with sample arguments.
type Shown struct{ b strings.Builder }

// Add adds the text call made.
func (s *Shown) Add(call, text string) { fmt.Fprintf(&s.b, "== %s\n%s\n\n", call, text) }

// Check compares the texts with the golden file at path, or rewrites the
// file when update is set.
func (s *Shown) Check(t *testing.T, path string, update bool) {
	t.Helper()
	got := s.b.String()
	if update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (go test -update writes it)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs: a change to what the model reads (CONTRIBUTING.md); go test -update rewrites it\n%s", path, firstDiff(string(want), got))
	}
}

func firstDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := range max(len(w), len(g)) {
		var a, b string
		if i < len(w) {
			a = w[i]
		}
		if i < len(g) {
			b = g[i]
		}
		if a != b {
			return fmt.Sprintf("line %d:\n- %s\n+ %s", i+1, a, b)
		}
	}
	return ""
}
