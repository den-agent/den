package server

import (
	"embed"
	"strings"
	"text/template"
)

// The sections of the system prompt that den writes are templates in
// prompts/, so that they read as the model reads them. The logic that
// picks what goes in them (which tools, which skills fit) stays in Go and
// hands them plain data. They are part of the binary and not overridden
// by a deployment: every deployment runs the harness the eval measures. A
// change to them is a change to what the model reads, which the golden
// files in testdata/ show (see CONTRIBUTING.md).
//
//go:embed prompts/*.tmpl
var promptFiles embed.FS

var prompts = template.Must(template.New("").Option("missingkey=error").Funcs(template.FuncMap{
	// list joins words as a sentence does: "a, b and c".
	"list": func(words []string) string {
		if len(words) < 2 {
			return strings.Join(words, "")
		}
		return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
	},
}).ParseFS(promptFiles, "prompts/*.tmpl"))

// render runs a template from prompts/, without the newline its file ends
// with. The data comes from this package, so an error is a bug.
func render(name string, data any) string {
	var b strings.Builder
	if err := prompts.ExecuteTemplate(&b, name, data); err != nil {
		panic(err)
	}
	return strings.TrimSuffix(b.String(), "\n")
}
