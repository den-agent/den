package egress

import (
	"errors"
	"flag"
	"fmt"
	"testing"

	"github.com/den-agent/harness/harnesstest"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden")

// TestMessagesGolden renders every piece of text this package shows the
// model, with sample arguments, into testdata/messages.golden: a change to
// one is a change to what the model reads (CONTRIBUTING.md), and to the
// harness's version. Every msg name in the package must be here (the
// module's root test checks it). A client prints the proxy's answers, or
// says only their status, as curl does for CONNECT.
func TestMessagesGolden(t *testing.T) {
	var s harnesstest.Shown
	s.Add("msgPrivate", msgPrivate)
	s.Add("msgResolvesTo", fmt.Errorf(msgResolvesTo, "10.0.0.7", ErrPrivate).Error())
	s.Add("msgRefusal(declined)", msgRefusal("rates.example.net", Decision{Verdict: Declined, Reason: "use the rates on file"}))
	s.Add("msgRefusal(refused)", msgRefusal("169.254.169.254", Decision{Verdict: Refused, Reason: msgPrivate}))
	s.Add("msgConnectTarget(target)", msgConnectTarget("example.com"))
	s.Add("msgNotProxyRequest", msgNotProxyRequest)
	s.Add("msgUnreachable(host, err)", msgUnreachable("api.example.com", errors.New("dial tcp 93.184.216.34:443: i/o timeout")))
	s.Check(t, "testdata/messages.golden", *update)
}
