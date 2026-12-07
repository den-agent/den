// Command flows checks docs/registry/ against the code, as
// `go test ./docs` does, and writes what the docs site renders from it.
//
//	go run ./docs/trace/cmd/flows [-o docs/src/generated/flows.json]
//
// It runs from the module's root and exits 1 on any problem.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/den-agent/harness/docs/trace"
)

func main() {
	out := flag.String("o", filepath.Join("docs", "src", "generated", "flows.json"), "where to write the site's data")
	root := flag.String("root", ".", "the module's root")
	flag.Parse()
	res, problems := trace.Build(*root)
	for _, p := range problems {
		fmt.Fprintln(os.Stderr, p)
	}
	if len(problems) > 0 {
		os.Exit(1)
	}
	data, err := json.MarshalIndent(res, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(*out), 0o750)
	}
	if err == nil {
		err = os.WriteFile(*out, append(data, '\n'), 0o600)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
