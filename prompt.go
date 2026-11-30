package agent

import (
	"fmt"
	"strings"
)

// systemPrompt builds the system prompt: the caller's Instructions, then
// the tools' Guidelines under <rules>. Tool descriptions are not repeated
// here because the model already gets them with the tool definitions. The
// prompt depends only on configuration, so it is the same on every turn
// and stays in the provider's prompt cache.
func systemPrompt(instructions string, tools []Tool) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(instructions))
	var rules []string
	for _, t := range tools {
		rules = append(rules, t.Guidelines...)
	}
	if len(rules) > 0 {
		b.WriteString("\n\n<rules>\n")
		for _, r := range rules {
			fmt.Fprintf(&b, "- %s\n", r)
		}
		b.WriteString("</rules>")
	}
	return b.String()
}
