// Package harness names the version of den's harness: what the model
// reads and how the loop treats it.
package harness

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"strings"
)

// The golden files are the record of what the model reads (the system
// prompt's sections, the history's view, and every other text a package
// shows it, in each one's messages.golden) and of what the harness does on
// a turn (the conformance cases). A change to either changes them in the
// same commit (CONTRIBUTING.md), so their content names the harness.
// packages lists the packages with a messages.golden.
//
//go:embed agent/testdata/*.golden server/testdata/*.golden sandbox/testdata/*.golden
//go:embed cmd/agent-tool/testdata/*.golden client/testdata/*.golden client/mcpsource/testdata/*.golden
//go:embed egress/testdata/*.golden cmd/fetch/testdata/*.golden
//go:embed conformance/cases
var golden embed.FS

// packages are the directories of the packages whose text the model reads,
// each with its testdata/messages.golden.
var packages = []string{"agent", "sandbox", "server", "cmd/agent-tool", "client", "client/mcpsource", "egress", "cmd/fetch"}

// Version is the harness's version: the first 12 hex digits of a sha256
// over the golden files, taken as sha256sum lists them, in byte order of
// their paths from the module's root:
//
//	printf '%s\n' {agent,server,sandbox,cmd/agent-tool,client,client/mcpsource,egress,cmd/fetch}/testdata/*.golden \
//	  conformance/cases/* | LC_ALL=C sort | xargs sha256sum | sha256sum | cut -c1-12
//
// Two builds whose golden files are the same have the same version, so a
// commit that changes only docs or internals keeps it, and a port that
// passes the conformance cases at a version names that version too. It
// names den's harness, not a deployment's settings, which the harness
// section also states.
var Version = version(golden)

func version(fsys fs.FS) string {
	var list strings.Builder
	err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		fmt.Fprintf(&list, "%s  %s\n", hex.EncodeToString(sum[:]), path)
		return nil
	})
	if err != nil {
		panic(err) // the files are part of the binary
	}
	sum := sha256.Sum256([]byte(list.String()))
	return hex.EncodeToString(sum[:])[:12]
}
