package sandbox

// The runtime talks to the supervisor inside the sandbox in JSON lines over
// the supervisor's stdin and stdout, one request and one reply at a time.

// Paths inside the sandbox.
const (
	Workspace      = "/workspace"
	OutDir         = "/workspace/.agent/out" // saved long outputs; kept with the workspace
	stateDir       = "/run/agent/state"      // the shell's directory and environment, kept between commands
	SocketDir      = "/run/agent/sock"       // where Config.Sockets is mounted
	CommandDir     = "/run/agent/bin"        // Config.Commands, as symlinks
	supervisorPath = "/run/agent/supervisor"
	superviseArg   = "__supervise"
)

type setup struct {
	MaxInline int       `json:"max_inline"`
	Forwards  []Forward `json:"forwards,omitempty"`
}

type request struct {
	Op      string    `json:"op"` // run, write, edit
	Name    string    `json:"name,omitempty"`
	Command string    `json:"command,omitempty"`
	Timeout int64     `json:"timeout_ms,omitempty"`
	Path    string    `json:"path,omitempty"`
	Content string    `json:"content,omitempty"`
	Edits   []Replace `json:"edits,omitempty"`
}

// Replace is one of an edit's replacements.
type Replace struct {
	Old string `json:"old_text" jsonschema:"Text to replace, exactly as it is in the file, including whitespace; it must occur once"`
	New string `json:"new_text" jsonschema:"Text to put in its place"`
}

type reply struct {
	Ready bool   `json:"ready,omitempty"`
	Err   string `json:"err,omitempty"` // the op failed; this is shown to the model
	// edit: an old text matched only loosely (see locate)
	Loose bool `json:"loose,omitempty"`
	// run
	Output   string `json:"output,omitempty"` // the whole output, if it fits in MaxInline
	Saved    string `json:"saved,omitempty"`  // otherwise, where it was saved; see also size, lines, head and tail
	Size     int    `json:"size,omitempty"`
	Kept     int    `json:"kept,omitempty"` // how much of it the file holds`
	Lines    int    `json:"lines,omitempty"`
	Head     string `json:"head,omitempty"`
	Tail     string `json:"tail,omitempty"`
	Exit     int    `json:"exit"`
	TimedOut bool   `json:"timed_out,omitempty"`
	// write, edit
	Path string `json:"path,omitempty"` // the absolute path written
}
