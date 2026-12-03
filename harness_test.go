package harness

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

// TestVersionCoversEveryGolden checks that Version is taken over every
// file the formula in its comment lists, read from disk, so that no
// golden file is left out of the binary (go:embed skips names that start
// with . or _).
func TestVersionCoversEveryGolden(t *testing.T) {
	disk := fstest.MapFS{}
	for _, pattern := range []string{"agent/testdata/*.golden", "server/testdata/*.golden", "conformance/cases/*"} {
		paths, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range paths {
			data, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			disk[filepath.ToSlash(p)] = &fstest.MapFile{Data: data}
		}
	}
	if len(disk) == 0 {
		t.Fatal("no golden files found")
	}
	if got := version(disk); got != Version {
		t.Errorf("the golden files on disk give %s, the embedded ones %s", got, Version)
	}
}
