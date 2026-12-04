package server

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/sandbox"
)

// historyDir is where a turn's compactions save the text of what they
// replace, in the workspace (experiment 0050).
const historyDir = ".agent/history"

// transcript returns a turn's agent.Turn.Transcript: it saves the text in
// the workspace, which the model can search, and is kept with it.
func transcript(env *turnSandbox) func(ctx context.Context, number int, text string) (string, error) {
	return func(ctx context.Context, number int, text string) (string, error) {
		if _, err := env.get(ctx); err != nil {
			return "", err
		}
		name := fmt.Sprintf("%04d.md", number)
		dir := filepath.Join(env.dir, filepath.FromSlash(historyDir))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			return "", err
		}
		return path.Join(sandbox.Workspace, historyDir, name), nil
	}
}

// writeTranscripts writes again each compaction transcript of history
// that the workspace at dir lacks: one that started empty, because the
// caller has no version of it any more, still has what each marker names.
func writeTranscripts(dir string, history []agent.Message, vision bool) error {
	for i, m := range history {
		c := m.Compaction
		if c == nil {
			continue
		}
		name := fmt.Sprintf("%04d.md", c.Number)
		if !slices.Contains(c.Transcripts, path.Join(sandbox.Workspace, historyDir, name)) {
			continue // this compaction saved none
		}
		file := filepath.Join(dir, filepath.FromSlash(historyDir), name)
		if _, err := os.Stat(file); err == nil {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, []byte(agent.Transcript(history, i, vision)), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// stillRunning returns a turn's agent.Turn.Running: a notice for each of
// the sandbox's jobs and each background call that has not ended.
func stillRunning(t *running, env *turnSandbox, subs *subagents) func(ctx context.Context) []string {
	return func(ctx context.Context) []string {
		var out []string
		if sb := env.started(); sb != nil {
			out = append(out, sb.Running(ctx)...)
		}
		if t != nil {
			out = append(out, t.runningBackground()...)
		}
		if subs != nil {
			out = append(out, subs.running(msgSubagentRunning)...)
		}
		return out
	}
}

// msgBackgroundRunning is a background call that has no result yet.
func msgBackgroundRunning(id, call string) string {
	return fmt.Sprintf("[background %s has not ended: %s]", id, call)
}
