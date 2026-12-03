package mcpsource

import (
	"flag"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/den-agent/harness/harnesstest"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden")

// TestMessagesGolden renders the text this package gives the model in an
// MCP tool's result into testdata/messages.golden: a change to one is a
// change to what the model reads (CONTRIBUTING.md), and to the harness's
// version. Every msg name in the package must be here (the module's root
// test checks it).
func TestMessagesGolden(t *testing.T) {
	var s harnesstest.Shown
	s.Add("msgSilentFailure", msgSilentFailure)
	s.Add("msgPart(text)", msgPart(&mcp.TextContent{Text: "12 orders"}))
	s.Add("msgPart(image)", msgPart(&mcp.ImageContent{MIMEType: "image/png", Data: make([]byte, 2048)}))
	s.Add("msgPart(audio)", msgPart(&mcp.AudioContent{MIMEType: "audio/wav", Data: make([]byte, 4096)}))
	s.Add("msgPart(link)", msgPart(&mcp.ResourceLink{Name: "report", URI: "https://example.com/report.pdf"}))
	s.Add("msgPart(resource text)", msgPart(&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: "file:///a.txt", Text: "hello"}}))
	s.Add("msgPart(resource blob)", msgPart(&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: "file:///a.pdf", MIMEType: "application/pdf", Blob: make([]byte, 512)}}))
	s.Add("msgPart(resource nil)", msgPart(&mcp.EmbeddedResource{}))
	s.Check(t, "testdata/messages.golden", *update)
}
