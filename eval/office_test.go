package eval

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Office files for the scenarios of experiment 0075: python-pptx and
// openpyxl for the model, as a product's image would have them, and
// readers of the files they make for the checks. An xlsx or pptx file is
// a zip of XML parts; the checks read the parts they need.

// officeLibs installs python-pptx and openpyxl once, with uv, into a
// directory the office scenarios mount into their sandboxes and put on
// PYTHONPATH. The sandbox runs the host's python3, so they are installed
// for it, and kept in the user's cache between runs.
var officeLibs = sync.OnceValues(func() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	// The python3 a sandbox command finds first, by the sandbox's PATH.
	python := ""
	for _, dir := range []string{"/usr/local/bin", "/usr/bin", "/bin"} {
		if _, serr := os.Stat(filepath.Join(dir, "python3")); serr == nil {
			python = filepath.Join(dir, "python3")
			break
		}
	}
	if python == "" {
		return "", errors.New("no python3 in /usr/local/bin, /usr/bin or /bin")
	}
	ver, err := exec.Command(python, "-c", "import sys; print('%d.%d' % sys.version_info[:2])").Output()
	if err != nil {
		return "", fmt.Errorf("python3: %w", err)
	}
	dir := filepath.Join(cache, "den-eval", "office-py"+strings.TrimSpace(string(ver)))
	if _, err := os.Stat(filepath.Join(dir, "pptx")); err == nil {
		return dir, nil
	}
	install := exec.Command("uv", "pip", "install", "-q", "--python", python, "--target", dir, "openpyxl==3.1.5", "python-pptx==1.0.2")
	if out, err := install.CombinedOutput(); err != nil {
		return "", fmt.Errorf("install openpyxl and python-pptx with uv: %w: %s", err, out)
	}
	return dir, nil
})

// zipParts is the parts of an Office file by name, or nil if it is not
// one.
func zipParts(data string) map[string]string {
	r, err := zip.NewReader(strings.NewReader(data), int64(len(data)))
	if err != nil {
		return nil
	}
	parts := map[string]string{}
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		parts[f.Name] = string(b)
	}
	return parts
}

var (
	relTag    = regexp.MustCompile(`<Relationship [^>]*>`)
	attrRe    = regexp.MustCompile(`(\w+(?::\w+)?)="([^"]*)"`)
	textRun   = regexp.MustCompile(`<a:t>([^<]*)</a:t>`)
	sheetTag  = regexp.MustCompile(`<sheet [^>]*>`)
	slideIDRe = regexp.MustCompile(`<p:sldId [^>]*>`)
	cellRe    = regexp.MustCompile(`(?s)<c ([^>]*?)(?:/>|>(.*?)</c>)`)
	formulaRe = regexp.MustCompile(`(?s)<f[^>]*>(.*?)</f>|<f[^>]*/>`)
	valueRe   = regexp.MustCompile(`(?s)<v>(.*?)</v>`)
	inlineRe  = regexp.MustCompile(`(?s)<t[^>]*>(.*?)</t>`)
	siRe      = regexp.MustCompile(`(?s)<si>(.*?)</si>`)
)

func attrs(tag string) map[string]string {
	m := map[string]string{}
	for _, a := range attrRe.FindAllStringSubmatch(tag, -1) {
		m[a[1]] = html.UnescapeString(a[2])
	}
	return m
}

// rels is a part's relationships, by id: the target, resolved against
// the part's directory, and the type.
func rels(parts map[string]string, part string) map[string][2]string {
	dir, name := path.Split(part)
	out := map[string][2]string{}
	for _, tag := range relTag.FindAllString(parts[dir+"_rels/"+name+".rels"], -1) {
		a := attrs(tag)
		target := a["Target"]
		if !strings.HasPrefix(target, "/") {
			target = path.Join(dir, target)
		}
		out[a["Id"]] = [2]string{strings.TrimPrefix(target, "/"), a["Type"]}
	}
	return out
}

// xlsxCell is a cell of a sheet: its formula, if any, and its value as
// text.
type xlsxCell struct {
	ref, formula, value string
}

// xlsxSheets is a workbook's sheets, by name, each a list of its cells.
func xlsxSheets(parts map[string]string) map[string][]xlsxCell {
	sis := siRe.FindAllStringSubmatch(parts["xl/sharedStrings.xml"], -1)
	shared := make([]string, 0, len(sis))
	for _, si := range sis {
		var b strings.Builder
		for _, t := range inlineRe.FindAllStringSubmatch(si[1], -1) {
			b.WriteString(html.UnescapeString(t[1]))
		}
		shared = append(shared, b.String())
	}
	targets := rels(parts, "xl/workbook.xml")
	sheets := map[string][]xlsxCell{}
	for _, tag := range sheetTag.FindAllString(parts["xl/workbook.xml"], -1) {
		a := attrs(tag)
		var cells []xlsxCell
		for _, c := range cellRe.FindAllStringSubmatch(parts[targets[a["r:id"]][0]], -1) {
			ca := attrs(c[1])
			cell := xlsxCell{ref: ca["r"]}
			if f := formulaRe.FindStringSubmatch(c[2]); f != nil {
				cell.formula = cmpOr(html.UnescapeString(f[1]), "(shared)")
			}
			v := ""
			if m := valueRe.FindStringSubmatch(c[2]); m != nil {
				v = html.UnescapeString(m[1])
			}
			switch ca["t"] {
			case "s":
				var i int
				fmt.Sscan(v, &i)
				if i >= 0 && i < len(shared) {
					v = shared[i]
				}
			case "inlineStr":
				if m := inlineRe.FindStringSubmatch(c[2]); m != nil {
					v = html.UnescapeString(m[1])
				}
			default:
			}
			cell.value = v
			cells = append(cells, cell)
		}
		sheets[a["name"]] = cells
	}
	return sheets
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// recalculated is an xlsx file opened and saved again by LibreOffice, so
// that its formulas have values: openpyxl writes formulas without them.
func recalculated(data string) (string, error) {
	dir, err := os.MkdirTemp("", "eval-recalc-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	in := filepath.Join(dir, "in", "book.xlsx")
	os.MkdirAll(filepath.Dir(in), 0o755)
	if err = os.WriteFile(in, []byte(data), 0o644); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	out := filepath.Join(dir, "out")
	cmd := exec.CommandContext(ctx, "soffice", "-env:UserInstallation=file://"+filepath.Join(dir, "profile"), "--headless", "--calc", "--convert-to", "xlsx", "--outdir", out, in)
	if b, cerr := cmd.CombinedOutput(); cerr != nil {
		return "", fmt.Errorf("soffice: %w: %s", cerr, b)
	}
	b, err := os.ReadFile(filepath.Join(out, "book.xlsx"))
	return string(b), err
}

// pptxSlide is a slide's text, whether it holds a picture, and the text
// of its speaker notes.
type pptxSlide struct {
	text, notes string
	picture     bool
}

// pptxSlides is a deck's slides, in order.
func pptxSlides(parts map[string]string) []pptxSlide {
	targets := rels(parts, "ppt/presentation.xml")
	tags := slideIDRe.FindAllString(parts["ppt/presentation.xml"], -1)
	slides := make([]pptxSlide, 0, len(tags))
	for _, tag := range tags {
		part := targets[attrs(tag)["r:id"]][0]
		s := pptxSlide{text: slideText(parts[part]), picture: strings.Contains(parts[part], "<p:pic>") || strings.Contains(parts[part], "<p:pic ")}
		for _, r := range rels(parts, part) {
			if strings.HasSuffix(r[1], "/notesSlide") {
				s.notes = slideText(parts[r[0]])
			}
		}
		slides = append(slides, s)
	}
	return slides
}

// slideText is the text of a part's runs, one space between them.
func slideText(xml string) string {
	runs := textRun.FindAllStringSubmatch(xml, -1)
	out := make([]string, 0, len(runs))
	for _, m := range runs {
		out = append(out, html.UnescapeString(m[1]))
	}
	return strings.Join(out, " ")
}

// plainDigits is s with its digit separators gone, so "1,234,500" reads as
// "1234500".
func plainDigits(s string) string {
	return strings.NewReplacer(",", "", ".", "", " ", "", " ", "").Replace(s)
}
