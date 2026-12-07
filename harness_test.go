package harness

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

// TestVersionCoversEveryGolden checks that Version is taken over every
// file the formula in its comment lists, read from disk, so that no
// golden file is left out of the binary (go:embed skips names that start
// with . or _).
// R-CTX-16.
func TestVersionCoversEveryGolden(t *testing.T) {
	disk := fstest.MapFS{}
	patterns := make([]string, 0, 1+len(packages))
	patterns = append(patterns, "e2e/cases/*")
	for _, dir := range packages {
		patterns = append(patterns, dir+"/testdata/*.golden")
	}
	for _, pattern := range patterns {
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

// TestEveryMessageInGolden checks that every msg constant, variable and
// function of a package whose text the model reads is rendered in its
// messages_test.go, so that a change to its wording changes the package's
// messages.golden and so the harness's version. A text the model reads is
// named msg..., or is in a template whose golden file covers it.
func TestEveryMessageInGolden(t *testing.T) {
	for _, dir := range packages {
		test, err := os.ReadFile(filepath.Join(dir, "messages_test.go"))
		if err != nil {
			t.Errorf("%s: %v: each package of packages renders its text there", dir, err)
			continue
		}
		for _, name := range msgNames(t, dir) {
			if !regexp.MustCompile(`\b` + name + `\b`).Match(test) {
				t.Errorf("%s: %s is not rendered in messages_test.go", dir, name)
			}
		}
	}
}

// msgNames are the top-level names in dir's non-test files that start
// with msg.
func msgNames(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range af.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && strings.HasPrefix(d.Name.Name, "msg") {
					names = append(names, d.Name.Name)
				}
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					if vs, ok := sp.(*ast.ValueSpec); ok {
						for _, n := range vs.Names {
							if strings.HasPrefix(n.Name, "msg") {
								names = append(names, n.Name)
							}
						}
					}
				}
			default:
			}
		}
	}
	return names
}
