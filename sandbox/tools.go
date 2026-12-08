package sandbox

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
	"time"

	"github.com/den-agent/den/agent"
	"github.com/google/jsonschema-go/jsonschema"
)

// The timeouts of bash (R-BOX-04).
const (
	DefaultTimeout = 2 * time.Minute  // how long bash waits before a command goes on as a job
	MaxTimeout     = 30 * time.Minute // the longest timeout a call can set
)

type bashInput struct {
	Command         string `json:"command"                     jsonschema:"Bash script to run"`
	Timeout         int    `json:"timeout,omitempty"           jsonschema:"Seconds to wait before the command goes on in the background; default 120, at most 1800"`
	RunInBackground bool   `json:"run_in_background,omitempty" jsonschema:"Start the command in the background and return at once"`
}

type writeInput struct {
	Path    string `json:"path"    jsonschema:"File path, absolute or relative to /workspace"`
	Content string `json:"content" jsonschema:"The whole content of the file"`
}

type viewInput struct {
	Path string `json:"path" jsonschema:"Image file path, absolute or relative to /workspace"`
}

// maxViews is the most images view shows in a turn (R-BOX-18).
const maxViews = 20

type editInput struct {
	Path    string    `json:"path"               jsonschema:"File path, absolute or relative to /workspace"`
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

// shownText is a command's output as the model reads it: all of it, or
// where it was saved and an excerpt (F-BOX-02's step 6). It is "" for no
// output.
func shownText(sh shown) string {
	if sh.Saved != "" {
		return agent.SavedOutput(sh.Saved, sh.Size, sh.Kept, sh.Lines, sh.Head, sh.Tail, sh.TailCut)
	}
	if sh.Unsaved != "" { // F-BOX-02 A6
		return agent.UnsavedOutput(sh.Unsaved, sh.Size, sh.Lines, sh.Head, sh.Tail, sh.TailCut)
	}
	return strings.TrimSuffix(sh.Output, "\n")
}

// AddEnv gives every later command these variables, such as secrets a
// turn gains as it goes.
func (s *Sandbox) AddEnv(ctx context.Context, vars map[string]string) error {
	r, err := s.do(ctx, request{Op: opEnv, Env: vars})
	if err == nil && r.Err != "" {
		err = errors.New(r.Err)
	}
	return err
}

// Tools returns the bash, write, edit and view tools, which run in this
// sandbox.
func (s *Sandbox) Tools() []agent.Tool {
	return ToolsOf(func(context.Context) (*Sandbox, error) { return s, nil })
}

// ToolsOf returns the bash, write, edit and view tools of the sandbox that get
// returns, so a model can be offered them while the sandbox starts. Each
// call waits for get, and fails with its error. The tools are F-BOX-02,
// F-BOX-04, F-BOX-05 and F-BOX-06.
func ToolsOf(get func(ctx context.Context) (*Sandbox, error)) []agent.Tool {
	do := func(ctx context.Context, req request) (reply, error) {
		s, err := get(ctx)
		if err != nil {
			return reply{}, err // F-BOX-02 E1
		}
		return s.do(ctx, req)
	}
	bash := agent.NewTool("bash",
		"Run a bash script in the sandbox. It starts in the directory the last script ended in, with the variables it exported. "+
			"The result is the output (stdout and stderr, in order) and the exit code.",
		func(ctx context.Context, in bashInput) (string, error) {
			// F-BOX-02 1.
			timeout := DefaultTimeout
			if in.Timeout > 0 {
				timeout = min(time.Duration(in.Timeout)*time.Second, MaxTimeout)
			}
			r, err := do(ctx, request{Op: opRun, Name: agent.CallID(ctx), Command: in.Command, Timeout: timeout.Milliseconds(), Background: in.RunInBackground})
			if ctx.Err() != nil { // F-BOX-02 E2, F-BOX-02 E3
				if errors.Is(context.Cause(ctx), agent.ErrStopped) {
					return msgStopped, nil
				}
				return msgCancelled, nil
			}
			if err != nil {
				return "", err // F-BOX-02 E4
			}
			var b strings.Builder
			if out := shownText(r.shown); out != "" {
				b.WriteString(out + "\n")
			}
			switch {
			case r.Moved: // F-BOX-02 A1
				b.WriteString(msgMoved(timeout, r.Job, r.File, r.NoFile))
			case r.Job > 0: // F-BOX-02 A2
				b.WriteString(msgStarted(r.Job, r.File, r.NoFile))
			default: // F-BOX-02 7.
				b.WriteString(msgExit(r.Exit))
			}
			return b.String(), nil
		})

	write := agent.NewTool("write",
		"Create a file, or replace all of a file. Parent directories are created. Use edit to change part of a file.",
		func(ctx context.Context, in writeInput) (string, error) {
			// F-BOX-04 1. · R-BOX-12
			r, err := do(ctx, request{Op: "write", Path: in.Path, Content: in.Content})
			if err != nil {
				return "", err // F-BOX-04 E1
			}
			return msgWrote(len(in.Content), r.Path), nil // F-BOX-04 3.
		})

	edit := agent.NewToolWith(editSchema, "edit",
		"Replace text in a file. For one replacement give old_text and new_text; for several in the same file, give edits instead, in one call. "+
			"Each old_text must match the file exactly and occur once in it; include enough of the lines around it to make it unique. "+
			"Either all the edits are made, or none.",
		func(ctx context.Context, in editInput) (string, error) {
			// F-BOX-05 2. prepareEdit has turned a complete old_text and
			// new_text into edits, so what is left of them here is a mistake.
			switch {
			case len(in.Edits) > 0 && (in.OldText != "" || in.NewText != ""): // F-BOX-05 E1
				return "", errors.New(msgEditForms)
			case len(in.Edits) == 0 && (in.OldText != "" || in.NewText != ""): // F-BOX-05 E1
				return "", errors.New(msgEditHalf)
			}
			r, err := do(ctx, request{Op: "edit", Path: in.Path, Edits: in.Edits})
			if err != nil {
				return "", err
			}
			return msgEdited(r.Path, len(in.Edits), r.Loose), nil // F-BOX-05 6.
		})
	edit.Prepare = prepareEdit

	var views atomic.Int32
	view := agent.NewTool("view",
		"Show you an image file: PNG, JPEG, GIF or WebP. To see a page of a document, a chart or a slide, make an image of it first. "+
			"An image stays in the conversation, so view only those you need.",
		func(ctx context.Context, in viewInput) (string, error) {
			// F-BOX-06 1.
			if views.Load() >= maxViews {
				return "", errors.New(msgTooManyViews(maxViews)) // F-BOX-06 E1
			}
			r, err := do(ctx, request{Op: "view", Path: in.Path})
			if err != nil {
				return "", err
			}
			// F-BOX-06 6.
			v := r.Image
			if err = agent.AddImage(ctx, agent.Image{Path: r.Path, MediaType: v.MediaType, Width: v.Width, Height: v.Height, Data: v.Data}); err != nil {
				return "", err // F-BOX-06 E5
			}
			views.Add(1)
			return msgViewed(r.Path, v), nil
		})
	return []agent.Tool{bash, write, edit, view}
}
