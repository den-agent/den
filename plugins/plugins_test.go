package plugins

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/den-agent/harness/plugin"
)

// TestRead reads and packs each plugin as a caller would: every part is
// den's to use, and each skill names the commands it needs.
func TestRead(t *testing.T) {
	entries, err := fs.ReadDir(FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	dirs := make([]string, 0, len(entries))
	for _, e := range entries {
		dirs = append(dirs, e.Name())
	}
	if !slices.Equal(dirs, Names) {
		t.Fatalf("FS has %v, Names says %v", dirs, Names)
	}
	for _, name := range Names {
		t.Run(name, func(t *testing.T) {
			sub, serr := fs.Sub(FS, name)
			if serr != nil {
				t.Fatal(serr)
			}
			dir := filepath.Join(t.TempDir(), name)
			if err := os.CopyFS(dir, sub); err != nil {
				t.Fatal(err)
			}
			p, err := plugin.Read(context.Background(), dir, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if p.Name != name || p.Version == "" || len(p.Skills) == 0 || len(p.Unsupported) > 0 || len(p.Notes) > 0 {
				t.Fatalf("read as:\n%s", p.Report())
			}
			for _, s := range p.Skills {
				if !slices.Contains(s.Requires, "fetch") {
					t.Errorf("skill %s requires %v, not fetch", s.Name, s.Requires)
				}
			}
			if _, err := plugin.Pack(context.Background(), p, io.Discard); err != nil {
				t.Fatal(err)
			}
		})
	}
}
