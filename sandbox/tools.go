package sandbox

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/den-agent/harness"
)

const (
	defaultTimeout = 2 * time.Minute
	maxTimeout     = 30 * time.Minute
)

type bashInput struct {
	Command string `json:"command" jsonschema:"Bash script to run"`
	Timeout int    `json:"timeout,omitempty" jsonschema:"Seconds before the command is killed; default 120, at most 1800"`
}

type writeInput struct {
	Path    string `json:"path" jsonschema:"File path, absolute or relative to bash's current directory"`
	Content string `json:"content" jsonschema:"The whole content of the file"`
}

type editInput struct {
	Path    string `json:"path" jsonschema:"File path, absolute or relative to bash's current directory"`
	OldText string `json:"old_text" jsonschema:"Text to replace, exactly as it is in the file, including whitespace; it must occur once"`
	NewText string `json:"new_text" jsonschema:"Text to put in its place"`
}

// Tools returns the bash, write and edit tools, which run in this sandbox.
func (s *Sandbox) Tools() []agent.Tool {
	bash := agent.NewTool("bash",
		"Run a bash script in the sandbox. It starts in the directory the last script ended in, with the variables it exported. "+
			"The result is the output (stdout and stderr, in order) and the exit code.",
		func(ctx context.Context, in bashInput) (string, error) {
			timeout := defaultTimeout
			if in.Timeout > 0 {
				timeout = min(time.Duration(in.Timeout)*time.Second, maxTimeout)
			}
			r, err := s.do(ctx, request{Op: "run", Name: agent.CallID(ctx), Command: in.Command, Timeout: timeout.Milliseconds()})
			if ctx.Err() != nil {
				if errors.Is(context.Cause(ctx), agent.ErrStopped) {
					return msgStopped, nil
				}
				return msgCancelled, nil
			}
			if err != nil {
				return "", err
			}
			if r.Err != "" {
				return "", errors.New(r.Err)
			}
			var b strings.Builder
			if r.Saved != "" {
				b.WriteString(agent.SavedOutput(r.Saved, r.Size, r.Lines, r.Head, r.Tail))
			} else {
				b.WriteString(strings.TrimSuffix(r.Output, "\n"))
			}
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			if r.TimedOut {
				b.WriteString(msgTimedOut(timeout))
			} else {
				b.WriteString(msgExit(r.Exit))
			}
			return b.String(), nil
		})

	write := agent.NewTool("write",
		"Create a file, or replace all of a file. Parent directories are created. Use edit to change part of a file.",
		func(ctx context.Context, in writeInput) (string, error) {
			r, err := s.do(ctx, request{Op: "write", Path: in.Path, Content: in.Content})
			if err == nil && r.Err != "" {
				err = errors.New(r.Err)
			}
			if err != nil {
				return "", err
			}
			return msgWrote(len(in.Content), r.Path), nil
		})

	edit := agent.NewTool("edit",
		"Replace one piece of text in a file. old_text must match the file exactly and occur once; "+
			"include enough of the lines around it to make it unique.",
		func(ctx context.Context, in editInput) (string, error) {
			r, err := s.do(ctx, request{Op: "edit", Path: in.Path, Old: in.OldText, New: in.NewText})
			if err == nil && r.Err != "" {
				err = errors.New(r.Err)
			}
			if err != nil {
				return "", err
			}
			return msgEdited(r.Path), nil
		})
	return []agent.Tool{bash, write, edit}
}
