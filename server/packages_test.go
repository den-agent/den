package server

import (
	"os"
	"strings"
	"testing"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/sandbox"
)

// TestPackages installs packages through a real package proxy
// (git-pkgs/proxy), reached the same way the sandbox reaches it:
//
//	PACKAGE_PROXY_TEST=127.0.0.1:18090 go test -run Packages ./server
//
// F-BOX-08.
func TestPackages(t *testing.T) {
	upstream := os.Getenv("PACKAGE_PROXY_TEST")
	if upstream == "" {
		t.Skip("set PACKAGE_PROXY_TEST to the proxy's host:port")
	}
	m := &script{steps: []string{
		"$ cd /tmp && npm init -y >/dev/null && npm install --no-audit --no-fund left-pad@1.3.0 2>&1 | tail -2 && ls node_modules",
		"$ npm view typescript dist-tags.latest",
		// Not every dev machine has pip, so fetch the index and a wheel the way pip would.
		`$ url=$(curl -sf "${PIP_INDEX_URL}requests/" | grep -o 'href="[^"]*requests-2.32.3-py3-none-any.whl' | cut -d'"' -f2) && curl -sf -o /tmp/r.whl "$url" && python3 -c 'import zipfile; print(zipfile.ZipFile("/tmp/r.whl").namelist()[0])'`,
		"$ mkdir -p /tmp/gm && cd /tmp/gm && go mod init x 2>/dev/null; go mod download -json golang.org/x/text@v0.20.0 | jq -r .Version",
		"done",
	}}
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}, PackageProxy: upstream})
	if err != nil {
		t.Fatal(err)
	}
	var outs []string
	res := srv.run(t.Context(), srv.cfg.Log, api.TurnRequest{ConversationID: "p", Instructions: "x", History: []agent.Message{agent.User("go")}}, nil, nil, nil, func(_ string, v any) {
		if e, ok := v.(agent.Event); ok && e.Type == agent.EventToolResult {
			outs = append(outs, e.Output)
			t.Log(e.Output)
		}
	})
	if res.Error != "" || len(outs) != 4 {
		t.Fatalf("%+v", res)
	}
	for i, want := range []string{"left-pad", "\n[exit code 0]", "requests/", "v0.20.0"} {
		if !strings.Contains(outs[i], want) || !strings.HasSuffix(outs[i], "[exit code 0]") {
			t.Errorf("command %d: %q", i+1, outs[i])
		}
	}
}
