package agent

import (
	"fmt"
	"strings"
)

// Render formats a request as text in the order the model sees it: the
// system prompt, the tool definitions, then the messages. Use it to log
// what the model saw, or in golden files.
func Render(r Request) string {
	var b strings.Builder
	fmt.Fprintf(&b, "=== system\n%s\n", r.System)
	for _, t := range r.Tools {
		fmt.Fprintf(&b, "=== tool %s\n%s\n%s\n", t.Name, t.Description, t.Schema)
	}
	b.WriteString(RenderMessages(r.Messages))
	return b.String()
}

func renderMessage(m Message) string {
	var b strings.Builder
	head := string(m.Role)
	if m.ToolCallID != "" {
		head += " " + m.ToolCallID
	}
	if m.IsError {
		head += " (error)"
	}
	if m.Notice {
		head += " (notice)"
	}
	fmt.Fprintf(&b, "=== %s\n", head)
	for _, n := range m.Memory {
		fmt.Fprintf(&b, "[memory] %s: %s\n", n.ID, n.Text)
	}
	if m.Context != "" {
		fmt.Fprintf(&b, "[context] %s\n", m.Context)
	}
	for _, sk := range m.Skills {
		fmt.Fprintf(&b, "[skill] %s\n", sk)
	}
	if m.Reasoning != "" {
		fmt.Fprintf(&b, "[reasoning] %s\n", m.Reasoning)
	}
	if m.Content != "" {
		fmt.Fprintf(&b, "%s\n", m.Content)
	}
	for _, c := range m.ToolCalls {
		fmt.Fprintf(&b, "[call %s] %s %s\n", c.ID, c.Name, c.Input)
	}
	for _, img := range m.Images {
		fmt.Fprintf(&b, "[image] %s %s %dx%d, %d bytes\n", img.Path, img.MediaType, img.Width, img.Height, len(img.Data))
	}
	if c := m.Compaction; c != nil {
		fmt.Fprintf(&b, "[compaction %d] at %d tokens, keeps %d messages\n", c.Number, c.Tokens, c.Keep)
		fmt.Fprintf(&b, "%s\n", markerText(c))
	}
	return b.String()
}

// RenderMessages formats messages the same way as Render, for example the
// messages a turn added.
func RenderMessages(msgs []Message) string {
	var b strings.Builder
	for _, m := range msgs {
		b.WriteString(renderMessage(m))
	}
	return b.String()
}
