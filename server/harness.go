package server

import (
	"fmt"
	"slices"

	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/sandbox"
)

// harnessSection returns the fixed section of the system prompt that explains how
// the harness works, from prompts/harness.tmpl. It depends only on configuration, so it is the same on
// every turn and stays in the prompt cache. It covers only the mechanics;
// guidance about the business comes from the caller, in the turn's
// instructions.
// toolView is the sandbox's tool that shows the model an image.
const toolView = "view"

// toolBash is the sandbox's tool that runs a command.
const toolBash = "bash"

// With egress or subagents, or on a turn that is not saved, all of which
// depend on the turn, it is the same on every turn alike.
func harnessSection(c *Config, vision, saved bool, eg *api.Egress, subagents bool) string {
	mode, fork := "", ""
	if subagents {
		mode, fork = c.Subagent, c.SubagentFork
	}
	tools := slices.DeleteFunc(slices.Clone(c.Tools), func(n string) bool { return n == toolView && !vision })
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
// while it runs, and end it (experiment 0054).
var subagentCommands = []string{"agent-run", "agent-steer", "agent-stop"}

// subagentSection is the harness section of a subagent agent-run starts: it
// works through bash alone (and view, if it sees images) on a read-only
// workspace, with no package proxy, and starts no subagent of its own.
func subagentSection(c *Config, vision bool) string {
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
