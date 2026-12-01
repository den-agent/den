package sandbox

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"time"

	"github.com/den-agent/harness/agent"
	"github.com/google/jsonschema-go/jsonschema"
)

const (
	defaultTimeout = 2 * time.Minute
	maxTimeout     = 30 * time.Minute
)

type bashInput struct {
	Command string `json:"command"           jsonschema:"Bash script to run"`
	Timeout int    `json:"timeout,omitempty" jsonschema:"Seconds before the command is killed; default 120, at most 1800"`
}

type writeInput struct {
	Path    string `json:"path"    jsonschema:"File path, absolute or relative to bash's current directory"`
	Content string `json:"content" jsonschema:"The whole content of the file"`
}

type editInput struct {
	Path    string    `json:"path"               jsonschema:"File path, absolute or relative to bash's current directory"`
	OldText string    `json:"old_text,omitempty" jsonschema:"For one replacement: the text to replace, exactly as it is in the file, including whitespace; it must occur once"`
	NewText string    `json:"new_text,omitempty" jsonschema:"For one replacement: the text to put in its place"`
	Edits   []Replace `json:"edits,omitempty"    jsonschema:"For several replacements in this file, instead of old_text and new_text; each is matched against the file as it is before this call"`
}

// editSchema makes edits a plain array with at least one item; by
// default a Go slice also accepts null.
var editSchema = func() *jsonschema.ForOptions {
	item, err := jsonschema.For[Replace](nil)
	if err != nil {
		panic(err)
	}
	one := 1
	return &jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[[]Replace](): {Type: "array", Items: item, MinItems: &one},
	}}
}()

// Tools returns the bash, write and edit tools, which run in this sandbox.
func (s *Sandbox) Tools() []agent.Tool {
	return ToolsOf(func(context.Context) (*Sandbox, error) { return s, nil })
}

// ToolsOf returns the bash, write and edit tools of the sandbox that get
// returns, so a model can be offered them while the sandbox starts. Each
// call waits for get, and fails with its error.
func ToolsOf(get func(ctx context.Context) (*Sandbox, error)) []agent.Tool {
	do := func(ctx context.Context, req request) (reply, error) {
		s, err := get(ctx)
		if err != nil {
			return reply{}, err
		}
		return s.do(ctx, req)
	}
	bash := agent.NewTool("bash",
		"Run a bash script in the sandbox. It starts in the directory the last script ended in, with the variables it exported. "+
			"The result is the output (stdout and stderr, in order) and the exit code.",
		func(ctx context.Context, in bashInput) (string, error) {
			timeout := defaultTimeout
			if in.Timeout > 0 {
				timeout = min(time.Duration(in.Timeout)*time.Second, maxTimeout)
			}
			r, err := do(ctx, request{Op: "run", Name: agent.CallID(ctx), Command: in.Command, Timeout: timeout.Milliseconds()})
			if ctx.Err() != nil {
				if errors.Is(context.Cause(ctx), agent.ErrStopped) {
					return msgStopped, nil
				}
				return msgCancelled, nil
			}
			if err != nil {
				return "", err
			}
			var b strings.Builder
			if r.Saved != "" {
				b.WriteString(agent.SavedOutput(r.Saved, r.Size, r.Kept, r.Lines, r.Head, r.Tail))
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
			r, err := do(ctx, request{Op: "write", Path: in.Path, Content: in.Content})
			if err != nil {
				return "", err
			}
			return msgWrote(len(in.Content), r.Path), nil
		})

	edit := agent.NewToolWith(editSchema, "edit",
		"Replace text in a file. For one replacement give old_text and new_text; for several in the same file, give edits instead, in one call. "+
			"Each old_text must match the file exactly and occur once in it; include enough of the lines around it to make it unique. "+
			"Either all the edits are made, or none.",
		func(ctx context.Context, in editInput) (string, error) {
			// prepareEdit has turned a complete old_text and new_text into
			// edits, so what is left of them here is a mistake.
			switch {
			case len(in.Edits) > 0 && (in.OldText != "" || in.NewText != ""):
				return "", errors.New(msgEditForms)
			case len(in.Edits) == 0 && (in.OldText != "" || in.NewText != ""):
				return "", errors.New(msgEditHalf)
			}
			r, err := do(ctx, request{Op: "edit", Path: in.Path, Edits: in.Edits})
			if err != nil {
				return "", err
			}
			return msgEdited(r.Path, len(in.Edits), r.Loose), nil
		})
	edit.Prepare = prepareEdit
	return []agent.Tool{bash, write, edit}
}
