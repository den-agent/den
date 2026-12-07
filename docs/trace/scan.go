package trace

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Ref is a place that names a flow, a step or branch of it, or a rule.
type Ref struct {
	File string `json:"file"` // relative to the module's root
	Line int    `json:"line"`
	Func string `json:"func,omitempty"`
}

// mark is a step or branch mark in the code: "3", "A2", "E4", or "" for a
// function that names the whole flow.
type mark struct {
	flow, mark string
	ref        Ref
}

// scan is what the code, the tests and the pages name.
type scan struct {
	code     []mark   // flow functions and the marks in them
	tests    []mark   // what tests name
	loose    []mark   // flow ids named in other code comments
	rules    []ruleAt // rules cited in code and tests
	unknown  []string // problems found while scanning
	pageIDs  map[string][]string
	pageFlow map[string][]string // page -> ids of its <Flow> components
}

type ruleAt struct {
	id  string
	ref Ref
}

var (
	anyFlow   = regexp.MustCompile(`\bF-[A-Z]+-\d{2}\b`)
	anyRule   = regexp.MustCompile(`\bR-[A-Z]+-\d{2}\b`)
	stepMark  = regexp.MustCompile(`^(?:(F-[A-Z]+-\d{2}) )?(\d+)\.(?:\s|$)`)
	branchTok = regexp.MustCompile(`^(?:(F-[A-Z]+-\d{2}) )?([AE][1-9]\d*)\b`)
	// testRef is a flow id in a test's comment and the steps and branches
	// after it: "F-TURN-01 E5, E7", "F-LOOP-01 4, A3 and E9".
	testRef = regexp.MustCompile(`\b(F-[A-Z]+-\d{2})((?:(?:,\s*|\s+and\s+|\s+)(?:[AE][1-9]\d*|\d+)\b)*)`)
	flowTag = regexp.MustCompile(`<Flow\s+id="([^"]+)"`)
	// experimentRef is an experiment or a run named in a Go comment: the
	// reason it stands for belongs in the registry or a design page. The
	// eval's scenarios, which are the experiments, and the docs' own code,
	// which checks their records, may name them.
	experimentRef = regexp.MustCompile(`\bexperiments? \d{4}\b|\bE(?:\d{4}|-suite)-r\d+\b`)
	recordDirs    = []string{"eval", "docs"}
	skipDirs      = map[string]bool{".git": true, "node_modules": true, "out": true, "spike": true, "survey": true, "testdata": true, "dist": true}
	pagesDir      = filepath.Join("docs", "src", "content", "docs")
	traceDir      = filepath.Join("docs", "trace") // its comments name ids as examples
	branchList    = regexp.MustCompile(`[AE][1-9]\d*|\d+`)
)

// scanAll reads every Go file under root, and the docs pages.
func scanAll(root string) (*scan, error) {
	s := &scan{pageIDs: map[string][]string{}, pageFlow: map[string][]string{}}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			rel, _ := filepath.Rel(root, path)
			if path != root && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".") || rel == traceDir) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		switch {
		case strings.HasSuffix(path, "_test.go"):
			return s.testFile(path, rel)
		case strings.HasSuffix(path, ".go"):
			return s.codeFile(path, rel)
		case strings.HasSuffix(path, ".mdx") && strings.HasPrefix(rel, pagesDir):
			return s.page(path, rel)
		}
		return nil
	})
	return s, err
}

// codeFile reads the flow functions of a Go file and the marks in them.
func (s *scan) codeFile(path, rel string) error {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	type flowFunc struct {
		name       string
		flows      []string
		start, end token.Pos
	}
	var funcs []flowFunc
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		name := funcName(fd)
		var flows []string
		if fd.Doc != nil {
			for _, id := range anyFlow.FindAllString(fd.Doc.Text(), -1) {
				flows = append(flows, id)
				s.code = append(s.code, mark{flow: id, ref: Ref{File: rel, Line: fset.Position(fd.Pos()).Line, Func: name}})
			}
		}
		funcs = append(funcs, flowFunc{name: name, flows: flows, start: fd.Body.Lbrace, end: fd.Body.Rbrace})
	}
	s.noExperiments(fset, f, rel)
	for _, g := range f.Comments {
		for _, c := range g.List {
			text := strings.TrimSpace(strings.TrimPrefix(c.Text, "//"))
			ref := Ref{File: rel, Line: fset.Position(c.Pos()).Line}
			for _, id := range anyRule.FindAllString(text, -1) {
				s.rules = append(s.rules, ruleAt{id: id, ref: ref})
			}
			marks := parseMarks(text)
			if len(marks) == 0 {
				for _, id := range anyFlow.FindAllString(text, -1) {
					s.loose = append(s.loose, mark{flow: id, ref: ref})
				}
				continue
			}
			var in *flowFunc
			for i := range funcs {
				if c.Pos() > funcs[i].start && c.Pos() < funcs[i].end {
					in = &funcs[i]
				}
			}
			if in == nil || len(in.flows) == 0 {
				s.unknown = append(s.unknown, ref.String()+": the mark "+strconv.Quote(text)+" is not in a function whose doc comment names a flow")
				continue
			}
			ref.Func = in.name
			for _, m := range marks {
				flows := in.flows
				if m.flow != "" {
					flows = []string{m.flow}
				}
				for _, fl := range flows {
					s.code = append(s.code, mark{flow: fl, mark: m.mark, ref: ref})
				}
			}
		}
	}
	return nil
}

// noExperiments reports each experiment or run a file's comments name.
func (s *scan) noExperiments(fset *token.FileSet, f *ast.File, rel string) {
	for _, d := range recordDirs {
		if strings.HasPrefix(rel, d+string(filepath.Separator)) {
			return
		}
	}
	for _, g := range f.Comments {
		for _, c := range g.List {
			if m := experimentRef.FindString(c.Text); m != "" {
				ref := Ref{File: rel, Line: fset.Position(c.Pos()).Line}
				s.unknown = append(s.unknown, ref.String()+": names "+strconv.Quote(m)+"; put the reason in docs/registry or a design page and cite the rule")
			}
		}
	}
}

// parseMarks reads the marks a comment starts with: a step ("3.") or a list
// of branches ("A2", "E4, E5"), each maybe with its flow ("F-TURN-01 E4").
func parseMarks(text string) []mark {
	if m := stepMark.FindStringSubmatch(text); m != nil {
		return []mark{{flow: m[1], mark: m[2]}}
	}
	var out []mark
	for {
		m := branchTok.FindStringSubmatch(text)
		if m == nil {
			return out
		}
		out = append(out, mark{flow: m[1], mark: m[2]})
		text = strings.TrimLeft(text[len(m[0]):], " ")
		rest, ok := strings.CutPrefix(text, ",")
		if !ok {
			return out
		}
		text = strings.TrimLeft(rest, " ")
	}
}

// testFile reads what a test file's comments name.
func (s *scan) testFile(path, rel string) error {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	s.noExperiments(fset, f, rel)
	for _, g := range f.Comments {
		text := g.Text()
		ref := Ref{File: rel, Line: fset.Position(g.Pos()).Line, Func: enclosing(f, g.Pos())}
		for _, id := range anyRule.FindAllString(text, -1) {
			s.rules = append(s.rules, ruleAt{id: id, ref: ref})
		}
		for _, m := range testRef.FindAllStringSubmatch(text, -1) {
			branches := branchList.FindAllString(m[2], -1)
			if len(branches) == 0 {
				s.tests = append(s.tests, mark{flow: m[1], ref: ref})
			}
			for _, b := range branches {
				s.tests = append(s.tests, mark{flow: m[1], mark: b, ref: ref})
			}
		}
	}
	return nil
}

// enclosing names the test a comment documents or is in: the function
// that contains it, or else the one it sits above.
func enclosing(f *ast.File, pos token.Pos) string {
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if (fd.Doc != nil && pos >= fd.Doc.Pos() && pos <= fd.Doc.End()) || (pos >= fd.Pos() && pos <= fd.End()) {
			return funcName(fd)
		}
	}
	return ""
}

// page reads the ids a docs page names and the flows it shows.
func (s *scan) page(path, rel string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(data)
	s.pageIDs[rel] = append(anyFlow.FindAllString(text, -1), anyRule.FindAllString(text, -1)...)
	for _, m := range flowTag.FindAllStringSubmatch(text, -1) {
		s.pageFlow[rel] = append(s.pageFlow[rel], m[1])
	}
	return nil
}

func funcName(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return fd.Name.Name
	}
	t := fd.Recv.List[0].Type
	if st, ok := t.(*ast.StarExpr); ok {
		t = st.X
	}
	if ix, ok := t.(*ast.IndexExpr); ok {
		t = ix.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name + "." + fd.Name.Name
	}
	return fd.Name.Name
}

func (r Ref) String() string { return r.File + ":" + strconv.Itoa(r.Line) }
