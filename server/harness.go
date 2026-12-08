package server

import (
	"fmt"
	"slices"

	"github.com/den-agent/den/api"
	"github.com/den-agent/den/sandbox"
)

// toolView is the sandbox's tool that shows the model an image.
const toolView = "view"

// toolBash is the sandbox's tool that runs a command.
const toolBash = "bash"

// toolEdit is the sandbox's tool that edits a file.
const toolEdit = "edit"

// harnessSection returns the section of the system prompt that explains
// how the harness works, from prompts/harness.tmpl: F-CTX-01's step 2
// (R-CTX-01). It covers only the mechanics; guidance about the business
// comes from the caller, in the turn's instructions.
func harnessSection(c *Config, vision, saved bool, eg *api.Egress, subagents bool) string {
	// 2.
	mode, fork := "", ""
	if subagents {
		mode, fork = c.Subagent, c.SubagentFork
	}
	tools := slices.DeleteFunc(slices.Clone(c.Tools), func(n string) bool { return n == toolView && !vision }) // A2
	return render("harness.tmpl", map[string]any{
		"Tools":          tools,
		"Saved":          saved,
		"WorkspaceLimit": size(c.WorkspaceLimit),
		"MaxInline":      size(int64(c.Sandbox.MaxInline)),
		"OutDir":         sandbox.OutDir,
		"DefaultTimeout": int(sandbox.DefaultTimeout.Seconds()),
		"PackageProxy":   c.PackageProxy != "",
		"Egress":         eg != nil,
		"Ask":            eg != nil && eg.Ask,
		"Fetch":          c.Fetch,
		"Subagent":       mode,
		"SubagentFork":   fork,
		"AsSubagent":     false,
	})
}

// subagentCommands are the commands that start a subagent, add to its task
// while it runs, and end it.
var subagentCommands = []string{"agent-run", "agent-steer", "agent-stop"}

// subagentSection is the harness section of a subagent agent-run starts,
// F-CTX-01's A3.
func subagentSection(c *Config, vision bool) string {
	// A3
	tools := []string{toolBash}
	if vision && slices.Contains(c.Tools, toolView) {
		tools = append(tools, toolView)
	}
	return render("harness.tmpl", map[string]any{
		"Tools":          tools,
		"WorkspaceLimit": size(c.WorkspaceLimit),
		"MaxInline":      size(int64(c.Sandbox.MaxInline)),
		"OutDir":         sandbox.SubagentOutDir,
		"DefaultTimeout": int(sandbox.DefaultTimeout.Seconds()),
		"PackageProxy":   false,
		"Egress":         false,
		"Ask":            false,
		"Fetch":          false,
		"Subagent":       "",
		"SubagentFork":   "",
		"AsSubagent":     true,
	})
}

func size(n int64) string {
	switch {
	case n >= 1<<30 && n%(1<<30) == 0:
		return fmt.Sprintf("%dGB", n>>30)
	case n >= 1<<20:
		return fmt.Sprintf("%dMB", n>>20)
	default:
		return fmt.Sprintf("%dKB", n>>10)
	}
}
