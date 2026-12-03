package main

import (
	"flag"
	"testing"

	"github.com/den-agent/harness/harnesstest"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden")

// TestMessagesGolden renders every piece of text this command shows the
// model, with sample arguments, into testdata/messages.golden: a change to
// one is a change to what the model reads (CONTRIBUTING.md), and to the
// harness's version. Every msg name in the package must be here (the
// module's root test checks it).
func TestMessagesGolden(t *testing.T) {
	var s harnesstest.Shown
	s.Add("msgUsage", msgUsage)
	s.Add("msgBadURL(s)", msgBadURL("ftp://example.com/x"))
	s.Add("msgStatus(status)", msgStatus("404 Not Found"))
	s.Add("msgSaved(n, media, path)", msgSaved(48213, "application/pdf", "report.pdf"))
	s.Add(`msgSaved(n, "", path)`, msgSaved(48213, "", "download"))
	s.Add("msgCut(n)", msgCut(maxBody))
	s.Check(t, "testdata/messages.golden", *update)
}
