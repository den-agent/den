package client

import (
	"errors"
	"flag"
	"testing"

	"github.com/den-agent/harness/harnesstest"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden")

// TestMessagesGolden renders the text this package gives the model, as
// the result of a caller's handler, into testdata/messages.golden: a change
// to one is a change to what the model reads (CONTRIBUTING.md), and to the
// harness's version.
func TestMessagesGolden(t *testing.T) {
	var s harnesstest.Shown
	s.Add("MemoryFull(4500, 4096)", MemoryFull(4500, 4096).Error())
	s.Add("msgCallUnread", msgCallUnread(errors.New("json: cannot unmarshal number into Go struct field Call.agent of type string")))
	s.Check(t, "testdata/messages.golden", *update)
}
