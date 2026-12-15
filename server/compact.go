package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/sandbox"
)

// historyDir is where a turn's compactions save the text of what they
// replace, in the workspace (R-CTX-10).
const historyDir = ".agent/history"

// transcript returns a turn's agent.Turn.Transcript, F-CTX-03's step 5:
// it saves the text in the workspace, which the model can search, and is
// kept with it.
func transcript(env *turnSandbox) func(ctx context.Context, number int, text string) (string, error) {
	return func(ctx context.Context, number int, text string) (string, error) {
		if _, err := env.get(ctx); err != nil {
			return "", err // A6
		}
		// 5.
		name := fmt.Sprintf("%04d.md", number)
		if err := writeInWorkspace(env.dir, path.Join(historyDir, name), []byte(text)); err != nil {
			return "", err
		}
		return path.Join(sandbox.Workspace, historyDir, name), nil
	}
}

// writeTranscripts writes again each compaction transcript of history
// that the workspace at dir lacks: F-CTX-05.
func writeTranscripts(dir string, history []agent.Message, vision bool) error {
	// 1.
	for i, m := range history {
		c := m.Compaction
		if c == nil {
			continue
		}
		name := fmt.Sprintf("%04d.md", c.Number)
		if !slices.Contains(c.Transcripts, path.Join(sandbox.Workspace, historyDir, name)) {
			continue // A1
		}
		rel := path.Join(historyDir, name)
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel))); err == nil {
			continue // A2
		}
		// 2.
		if err := writeInWorkspace(dir, rel, []byte(agent.Transcript(history, i, vision))); err != nil {
			return err // E1
		}
	}
	return nil
}

// stillRunning returns a turn's agent.Turn.Running, F-CTX-03's step 6: a
// notice for each of the sandbox's jobs, background calls and subagents
// that has not ended.
func stillRunning(t *running, env *turnSandbox, subs *subagents) func(ctx context.Context) []string {
	return func(ctx context.Context) []string {
		// 6.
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

// writeInWorkspace writes a file of the runtime's own at rel, a slash path
// in the workspace at dir, making its directories. It goes through a root
// of the workspace, so a link the model left on the way does not lead out
// of it, and opens without blocking, so a pipe the model left there does
// not hold the turn: anything but a regular file is refused (R-WS-08).
func writeInWorkspace(dir, rel string, data []byte) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	rel = filepath.FromSlash(rel)
	if err = root.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
		return err
	}
	f, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|syscall.O_NONBLOCK, 0o644)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("%s: not a regular file", rel)
	}
	if err == nil {
		err = f.Truncate(0)
	}
	if err == nil {
		_, err = f.Write(data)
	}
	return errors.Join(err, f.Close())
}
