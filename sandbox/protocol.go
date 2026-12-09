package sandbox

// The runtime talks to the supervisor inside the sandbox in JSON lines over
// the supervisor's stdin and stdout, one request and one reply at a time.
// Between replies the supervisor also writes a line for each background
// job that ends, with ended set, and the reply to each progress request,
// with its id: progress is answered at once, even while a command runs.
// The runtime tells them apart by those fields.

// opRun is the request that runs a command; opProgress asks how far the
// running command and jobs have got; opEnv adds variables to every
// command after it.
const (
	opRun      = "run"
	opProgress = "progress"
	opEnv      = "env"
)

// Paths inside the sandbox.
const (
	Workspace      = "/workspace"
	OutDir         = "/workspace/.agent/out" // saved long outputs; kept with the workspace
	SubagentOutDir = "/tmp/.agent/out"       // saved long outputs, in a sandbox whose workspace is read-only
	stateDir       = "/run/agent/state"      // the shell's directory and environment, kept between commands
	JobDir         = "/run/agent/jobs"       // N.pid holds the PID of job N's process group while it runs
	SocketDir      = "/run/agent/sock"       // where Config.Sockets is mounted
	CommandDir     = "/run/agent/bin"        // Config.Commands, as symlinks
	supervisorPath = "/run/agent/supervisor"
	superviseArg   = "__supervise"
)

// ToolCallEnv is the variable a command starts with that holds the id of
// the tool call that runs it (a run request's Name), so what the command
// starts, a job's processes included, can say which call it came from:
// agent-tool sends it with each source call (R-CALL-16).
const ToolCallEnv = "AGENT_TOOL_CALL"

type setup struct {
	MaxInline int       `json:"max_inline"`
	Forwards  []Forward `json:"forwards,omitempty"`
	OutDir    string    `json:"out_dir,omitempty"` // "" means OutDir
}

type request struct {
	Op      string `json:"op"`           // run, write, edit, view, env, progress
	ID      int    `json:"id,omitempty"` // progress: echoed in its reply
	Name    string `json:"name,omitempty"`
	Command string `json:"command,omitempty"`
	// Timeout is how long run waits for the command before it moves the
	// command to the background as a job.
	Timeout    int64     `json:"timeout_ms,omitempty"`
	Background bool      `json:"background,omitempty"` // run: start the command as a job and reply at once
	Path       string    `json:"path,omitempty"`
	Content    string    `json:"content,omitempty"`
	Edits      []Replace `json:"edits,omitempty"`
	// Env, for env, is variables every later command starts with, on top
	// of what the last one exported.
	Env map[string]string `json:"env,omitempty"`
}

// Replace is one of an edit's replacements.
type Replace struct {
	Old string `json:"old_text" jsonschema:"Text to replace, exactly as it is in the file, including whitespace; it must occur once"`
	New string `json:"new_text" jsonschema:"Text to put in its place"`
}

type reply struct {
	// run: the command's output, and its exit code (Exit) unless it became
	// a job
	shown

	Ready bool   `json:"ready,omitempty"`
	Err   string `json:"err,omitempty"` // the op failed; this is shown to the model
	// edit: an old text matched only loosely (see locate)
	Loose bool `json:"loose,omitempty"`
	Exit  int  `json:"exit"`
	// run, when the command is a job: its number and the file its output
	// goes on to. Moved means the command outlasted its timeout; otherwise
	// it was started as a job.
	Job   int    `json:"job,omitempty"`
	File  string `json:"file,omitempty"`
	Moved bool   `json:"moved,omitempty"`
	// NoFile: why a job has no file (File is "").
	NoFile string `json:"no_file,omitempty"`
	// write, edit, view
	Path string `json:"path,omitempty"` // the absolute path written, or read
	// view: the image, downscaled
	Image *viewed `json:"image,omitempty"`

	// progress: its request's id, each job still running, by number, and
	// the command a run waits for, if one runs
	ID      int        `json:"id,omitempty"`
	Running []progress `json:"running,omitempty"`
	Current *progress  `json:"current,omitempty"`

	Ended *ended `json:"ended,omitempty"` // not a reply: a job ended
}

// progress is how far a running job, or the command a run waits for, has
// got: the end of its output so far, from the start of a line, at most
// progressMax bytes. Cut means earlier output is left out.
type progress struct {
	Job  int    `json:"job,omitempty"`
	Tail string `json:"tail,omitempty"`
	Cut  bool   `json:"cut,omitempty"`
}

// shown is a command's output as the model sees it: all of it, or where
// it was saved and an excerpt.
type shown struct {
	Output string `json:"output,omitempty"` // the whole output, if it fits in MaxInline
	Saved  string `json:"saved,omitempty"`  // otherwise, where it was saved; see also size, lines, head and tail
	Size   int    `json:"size,omitempty"`
	Kept   int    `json:"kept,omitempty"` // how much of it the file holds
	Lines  int    `json:"lines,omitempty"`
	Head   string `json:"head,omitempty"`
	Tail   string `json:"tail,omitempty"`
	// TailCut: tail starts inside a line.
	TailCut bool `json:"tail_cut,omitempty"`
	// Unsaved: the output is longer than MaxInline but has no file, for
	// this reason.
	Unsaved string `json:"unsaved,omitempty"`
}

// ended is a job that ended: its whole output and its exit code.
type ended struct {
	shown

	Job  int `json:"job"`
	Exit int `json:"exit"`
}
