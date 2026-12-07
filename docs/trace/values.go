package trace

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// placeholder is a value the registry's text names: {agent.maxCuts}, or
// {server.maxBody|bytes} to read a number as a size.
var placeholder = regexp.MustCompile(`\{([a-z][a-z0-9/]*)\.([A-Za-z_][A-Za-z0-9_]*)(?:\|([a-z]+))?\}`)

// packages type-checks the module's packages it is asked for, from their
// source, with their imports' export data.
type packages struct {
	root, module string
	fset         *token.FileSet
	exports      map[string]string // import path -> export data file
	checked      map[string]*checked
}

type checked struct {
	pkg  *types.Package
	info *types.Info
	vars map[string]ast.Expr // a package variable's initial value
	err  error
}

func newPackages(root string, dirs []string) (*packages, error) {
	mod, err := modulePath(root)
	if err != nil {
		return nil, err
	}
	p := &packages{root: root, module: mod, fset: token.NewFileSet(), exports: map[string]string{}, checked: map[string]*checked{}}
	args := []string{"list", "-export", "-deps", "-f", "{{.ImportPath}}\t{{.Export}}"}
	for _, d := range dirs {
		args = append(args, "./"+d)
	}
	cmd := exec.CommandContext(context.Background(), "go", args...)
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w: %s", err, stderr.String())
	}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		if path, file, ok := strings.Cut(sc.Text(), "\t"); ok && file != "" {
			p.exports[path] = file
		}
	}
	return p, nil
}

func modulePath(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return "", err
	}
	for line := range strings.Lines(string(data)) {
		if rest, ok := strings.CutPrefix(line, "module "); ok {
			return strings.TrimSpace(rest), nil
		}
	}
	return "", fmt.Errorf("%s/go.mod has no module line", root)
}

// check type-checks the package in dir, relative to the module's root.
func (p *packages) check(dir string) *checked {
	if c := p.checked[dir]; c != nil {
		return c
	}
	c := &checked{vars: map[string]ast.Expr{}}
	p.checked[dir] = c
	entries, err := os.ReadDir(filepath.Join(p.root, dir))
	if err != nil {
		c.err = err
		return c
	}
	var files []*ast.File
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(p.fset, filepath.Join(p.root, dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			c.err = err
			return c
		}
		files = append(files, f)
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, spec := range gd.Specs {
				vs, _ := spec.(*ast.ValueSpec)
				for i, n := range vs.Names {
					if i < len(vs.Values) {
						c.vars[n.Name] = vs.Values[i]
					}
				}
			}
		}
	}
	imp := importer.ForCompiler(p.fset, "gc", func(path string) (io.ReadCloser, error) {
		file, ok := p.exports[path]
		if !ok {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(file)
	})
	c.info = &types.Info{Types: map[ast.Expr]types.TypeAndValue{}}
	conf := types.Config{Importer: imp}
	c.pkg, c.err = conf.Check(p.module+"/"+dir, p.fset, files, c.info)
	return c
}

// value reads name in the package at dir: a constant, or a package
// variable whose initial value is constant.
func (p *packages) value(dir, name string) (constant.Value, types.Type, error) {
	c := p.check(dir)
	if c.err != nil {
		return nil, nil, fmt.Errorf("package %s: %w", dir, c.err)
	}
	obj := c.pkg.Scope().Lookup(name)
	switch o := obj.(type) {
	case *types.Const:
		return o.Val(), o.Type(), nil
	case *types.Var:
		if e, ok := c.vars[name]; ok {
			if tv := c.info.Types[e]; tv.Value != nil {
				return tv.Value, o.Type(), nil
			}
		}
		return nil, nil, fmt.Errorf("%s.%s is a variable without a constant value", dir, name)
	case nil:
		return nil, nil, fmt.Errorf("%s has no %s", dir, name)
	default:
		return nil, nil, fmt.Errorf("%s.%s is not a constant or a variable", dir, name)
	}
}

// constants returns the string constants of the package at dir whose
// names start with prefix, by value.
func (p *packages) constants(dir, prefix string) (map[string]bool, error) {
	c := p.check(dir)
	if c.err != nil {
		return nil, fmt.Errorf("package %s: %w", dir, c.err)
	}
	out := map[string]bool{}
	for _, name := range c.pkg.Scope().Names() {
		if o, ok := c.pkg.Scope().Lookup(name).(*types.Const); ok && strings.HasPrefix(name, prefix) && o.Val().Kind() == constant.String {
			out[constant.StringVal(o.Val())] = true
		}
	}
	return out, nil
}

// jsonFields returns the JSON names of a struct type's fields.
func (p *packages) jsonFields(dir, typeName string) (map[string]bool, error) {
	c := p.check(dir)
	if c.err != nil {
		return nil, fmt.Errorf("package %s: %w", dir, c.err)
	}
	tn, ok := c.pkg.Scope().Lookup(typeName).(*types.TypeName)
	if !ok {
		return nil, fmt.Errorf("%s has no type %s", dir, typeName)
	}
	st, ok := tn.Type().Underlying().(*types.Struct)
	if !ok {
		return nil, fmt.Errorf("%s.%s is not a struct", dir, typeName)
	}
	out := map[string]bool{}
	for i := range st.NumFields() {
		tag := reflect.StructTag(st.Tag(i)).Get("json")
		name, _, _ := strings.Cut(tag, ",")
		if name != "" && name != "-" {
			out[name] = true
		}
	}
	return out, nil
}

// format writes a value as the docs read it.
func format(v constant.Value, t types.Type, hint string) (string, error) {
	switch {
	case hint == "bytes":
		n, ok := constant.Int64Val(constant.ToInt(v))
		if !ok {
			return "", fmt.Errorf("%s is not a size", v)
		}
		return bytesText(n), nil
	case hint != "":
		return "", fmt.Errorf("unknown hint %q", hint)
	case t != nil && t.String() == "time.Duration":
		n, _ := constant.Int64Val(constant.ToInt(v))
		return durationText(time.Duration(n)), nil
	case v.Kind() == constant.String:
		return constant.StringVal(v), nil
	default:
		return v.ExactString(), nil
	}
}

func bytesText(n int64) string {
	for _, u := range []struct {
		size int64
		name string
	}{{1 << 30, "GB"}, {1 << 20, "MB"}, {1 << 10, "KB"}} {
		if n >= u.size && n%u.size == 0 {
			return strconv.FormatInt(n/u.size, 10) + u.name
		}
	}
	return strconv.FormatInt(n, 10) + " bytes"
}

func durationText(d time.Duration) string {
	for _, u := range []struct {
		size time.Duration
		name string
	}{{time.Hour, "hour"}, {time.Minute, "minute"}, {time.Second, "second"}, {time.Millisecond, "millisecond"}} {
		if d >= u.size && d%u.size == 0 {
			n := int64(d / u.size)
			if n == 1 {
				return "1 " + u.name
			}
			return strconv.FormatInt(n, 10) + " " + u.name + "s"
		}
	}
	return d.String()
}
