package sandbox

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"time"

	"github.com/den-agent/harness"
	"github.com/google/jsonschema-go/jsonschema"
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
	Path  string    `json:"path" jsonschema:"File path, absolute or relative to bash's current directory"`
	Edits []Replace `json:"edits" jsonschema:"The replacements, each matched against the file as it is before this call"`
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

	edit := agent.NewToolWith(editSchema, "edit",
		"Replace pieces of text in a file, in one call. Each old_text must match the file exactly and occur once in it; "+
			"include enough of the lines around it to make it unique. Either all the edits are made, or none.",
		func(ctx context.Context, in editInput) (string, error) {
			r, err := s.do(ctx, request{Op: "edit", Path: in.Path, Edits: in.Edits})
			if err == nil && r.Err != "" {
				err = errors.New(r.Err)
			}
			if err != nil {
				return "", err
			}
			return msgEdited(r.Path, len(in.Edits), r.Loose), nil
		})
	edit.Prepare = prepareEdit
	return []agent.Tool{bash, write, edit}
}
