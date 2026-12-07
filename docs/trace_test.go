package docs

import (
	"testing"

	"github.com/den-agent/harness/docs/trace"
)

// TestTrace checks docs/registry/ against the code, the tests and
// the pages: see the file's header. `go test ./docs -v` lists the
// exceptions of done flows that no test names yet.
func TestTrace(t *testing.T) {
	out, problems := trace.Build("..")
	for _, p := range problems {
		t.Error(p)
	}
	if out != nil {
		for _, u := range out.Untested() {
			t.Log("untested:", u)
		}
	}
}
