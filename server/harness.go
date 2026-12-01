package server

import (
	"fmt"
)

// harness returns the fixed section of the system prompt that explains how
// the harness works, from prompts/harness.tmpl. It depends only on configuration, so it is the same on
// every turn and stays in the prompt cache. It covers only the mechanics;
// guidance about the business comes from the caller, in the turn's
// instructions.
func harness(c *Config) string {
	return render("harness.tmpl", map[string]any{
		"Tools":          c.Tools,
		"ExpireDays":     c.ExpireDays,
		"WorkspaceLimit": size(c.WorkspaceLimit),
		"MaxInline":      size(int64(c.Sandbox.MaxInline)),
		"OutDir":         "/workspace/.agent/out",
		"PackageProxy":   c.PackageProxy != "",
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
