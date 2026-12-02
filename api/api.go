// Package api is den's HTTP API: the bodies of its requests and the
// events of a turn's stream. The server serves it, and the client package
// calls it.
//
// The API follows the HTTP contract of Amazon Bedrock AgentCore Runtime,
// so the same runtime serves a cluster, where callers reach it directly,
// and AgentCore, where each session is a microVM of its own:
//
//	POST /invocations  application/json: an Invocation
//	                     turn         200, then an SSE stream
//	                     control      200, {}
//	                     call_result  200, {}
//	                     call_file    200, the file (application/zstd or application/octet-stream)
//	                   application/zstd: a skill's bundle (tar.zst)
//	                                  200, Added
//	GET  /ping         200, Ping
//
// A refusal is an Error with a Code, sent with status 200: AgentCore
// replaces a 4xx or 5xx from the runtime with an error of its own, which
// would lose the code.
//
// den checks no caller: whoever reaches it can run turns. In a cluster a
// network policy lets only the caller reach it; on AgentCore, AWS lets
// only the callers the runtime's IAM policy allows invoke it.
//
// Every request names its conversation, in SessionHeader too. AgentCore
// sends the requests with the same session ID to the same microVM, so a
// running turn's controls and call results, and the bundles it lacks,
// reach the runtime that runs it. The body's conversation is the one that
// counts: a request whose header names another is refused with
// CodeBadRequest, since it reached a runtime chosen for another
// conversation. A request with no header, as in a cluster, is not checked.
//
// A turn names each skill by digest, and may give a URL the runtime
// fetches the bundle from if it lacks it. A skill the runtime lacks and
// does not get from its URL gets the turn an Error with CodeMissingSkills:
// the caller uploads those bundles and sends the turn again. Each runtime
// keeps its own bundles, and drops the ones used longest ago when they
// outgrow its cache.
//
// The stream's events are named by their type: the agent's events
// (agent.Event), a Call whenever the model calls one of the turn's tools,
// and a TurnResult last.
package api

import (
	"encoding/json"
	"time"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/source"
)

// The names of the stream's events that are not the agent's.
const (
	EventCall   = "call"   // a Call: run it and post its CallResult
	EventResult = "result" // the TurnResult, last
)

// SessionHeader is AgentCore's session header. The client sets it to the
// conversation's ID, which on AgentCore must be 33 to 256 characters.
const SessionHeader = "X-Amzn-Bedrock-AgentCore-Runtime-Session-Id"

// Invocation is the body of a JSON POST /invocations. Exactly one of its
// fields is set.
type Invocation struct {
	Turn       *TurnRequest    `json:"turn,omitempty"`
	Control    *ControlRequest `json:"control,omitempty"`
	CallResult *CallResult     `json:"call_result,omitempty"`
	CallFile   *CallFile       `json:"call_file,omitempty"`
}

// Added is the answer to a skill's bundle: its digest, which the caller
// checks is the one it meant to send.
type Added struct {
	Digest string `json:"digest"` // sha256:<hex>
}

// Ping is the answer to GET /ping. Status is "Healthy", or "HealthyBusy"
// while a turn runs, which keeps an AgentCore session alive.
type Ping struct {
	Status string `json:"status"`
}

// TurnRequest is a turn: Invocation.Turn.
type TurnRequest struct {
	ConversationID string          `json:"conversation_id"`
	TurnID         string          `json:"turn_id,omitempty"` // the caller's ID for the turn, which controls and call results must name
	Instructions   string          `json:"instructions"`      // the caller's part of the system prompt
	History        []agent.Message `json:"history"`
	// Sources are the turn's tool sources. Each is a command in the
	// sandbox whose subcommands are its tools. The caller runs every call
	// (see Call), so it sends only the tools this turn may use.
	Sources []Source `json:"sources,omitempty"`
	Skills  []Skill  `json:"skills,omitempty"` // mounted at /skills and listed in the system prompt
	// MemoryTool offers den's memory tool, `memory update`, and the system
	// prompt's section on when to use it. Its calls come as Calls of
	// MemorySource and MemoryTool, which the caller must run: it keeps the
	// notes, and sends them back on a user message (agent.Message.Memory).
	MemoryTool bool      `json:"memory_tool,omitempty"`
	Model      string    `json:"model,omitempty"`     // the model name at the gateway; "" means the runtime's default
	ModelKey   string    `json:"model_key,omitempty"` // the gateway key for this turn; "" means the runtime's own
	Deadline   time.Time `json:"deadline,omitzero"`   // capped at the runtime's longest
}

// The source and tool of den's memory tool (TurnRequest.MemoryTool).
const (
	MemorySource = "memory"
	MemoryTool   = "update"
)

// MemoryUpdate is the input of a call to the memory tool: the ids of the
// notes to delete and the notes to add, one line each. A note is changed
// by deleting it and adding the new one, so one call holds every change
// and is applied, or declined, as a whole.
type MemoryUpdate struct {
	Delete []string `json:"delete,omitempty"`
	Add    []string `json:"add,omitempty"`
}

// MemoryUpdated is the memory tool's result: the ids the caller gave the
// added notes, in the order of MemoryUpdate.Add.
type MemoryUpdated struct {
	Added []string `json:"added"`
}

// Source is a tool source: a command name and its tools.
type Source struct {
	Name  string        `json:"name"` // lowercase letters, digits and -, not a command the sandbox has
	Tools []source.Tool `json:"tools"`
}

// Skill names a skill for a turn: its name, as its SKILL.md gives it, and
// the sha256 of its bundle, which says which version it is.
type Skill struct {
	Name   string `json:"name"`
	Digest string `json:"digest"` // sha256:<hex> of the bundle
	// URL, if set, is where the runtime fetches the bundle when it lacks
	// it, such as a presigned GET on the caller's bucket. It must be at
	// one of the runtime's origins (SKILLS_ORIGINS). The digest, not the
	// URL, says which bundle it is: one whose sha256 differs fails, and so
	// does a fetch, which gets the turn refused with CodeMissingSkills as if there were no URL.
	URL string `json:"url,omitempty"`
}

// Error is the body of a refusal.
type Error struct {
	Error string `json:"error"`
	Code  string `json:"code"` // one of the Code constants
	// MissingSkills are the digests a turn names that the runtime does not
	// have and did not get from their URLs (CodeMissingSkills). Upload
	// them, then send the turn again.
	MissingSkills []string `json:"missing_skills,omitempty"`
}

// The codes of a refusal.
const (
	CodeBadRequest    = "bad_request"    // the request is wrong; Error says how
	CodeBusy          = "busy"           // the conversation already has a turn running
	CodeUnavailable   = "unavailable"    // the runtime is full or shutting down; try again, or elsewhere
	CodeMissingSkills = "missing_skills" // upload MissingSkills, then send the turn again
	CodeNoTurn        = "no_turn"        // the turn a control or call result names is not running, or is ending
	CodeNoCall        = "no_call"        // the call is not waiting: it timed out, or already has a result
	CodeTooLarge      = "too_large"      // a bundle over the runtime's limit
)

// TurnResult is the data of a turn's last event, "result".
type TurnResult struct {
	Messages []agent.Message `json:"messages"` // what the turn added; the same messages as in the step events
	Usage    agent.Usage     `json:"usage"`
	Stop     string          `json:"stop,omitempty"`
	// Error is set when the turn failed, because a model call failed or
	// the workspace or sandbox did not start. Messages still holds the
	// steps that finished.
	Error string `json:"error,omitempty"`
	// WorkspaceError is set when the workspace could not be saved. The
	// previously saved workspace is kept.
	WorkspaceError string `json:"workspace_error,omitempty"`
	// SkillErrors says, by skill name, why a skill the turn named was left
	// out, such as a SKILL.md that names another skill or a command in
	// metadata.requires that the image lacks. The turn ran without it.
	SkillErrors map[string]string `json:"skill_errors,omitempty"`
}

// ControlRequest pauses, stops or steers a running turn:
// Invocation.Control. TurnID must name the turn that is running, so a
// control meant for a turn that has already ended never affects the next
// one.
type ControlRequest struct {
	ConversationID string `json:"conversation_id"`
	TurnID         string `json:"turn_id"`
	Action         string `json:"action"`            // one of the Action constants
	Content        string `json:"content,omitempty"` // steer: what the user wrote
	Context        string `json:"context,omitempty"` // steer: used as the user message's Context
}

// The actions of a control. A pause takes effect once the running tool
// calls finish, and the turn ends with stop "paused". A stop takes effect
// at once and kills running commands. A steer adds a user message before
// the next model call.
const (
	ActionPause = "pause"
	ActionStop  = "stop"
	ActionSteer = "steer"
)

// Call is the data of a "call" event: the model called one of the turn's
// tools. Its input has been checked against the tool's input schema. The
// caller runs it and sends its CallResult; until then, the command in the
// sandbox waits.
type Call struct {
	ID     string          `json:"id"`
	Source string          `json:"source"`
	Tool   string          `json:"tool"`
	Input  json.RawMessage `json:"input"`
	// TraceContext is the W3C trace context (traceparent, tracestate) of
	// the runtime's span for the call, so the caller's span for running it
	// can be that span's child. Empty when the runtime traces nothing.
	TraceContext map[string]string `json:"trace_context,omitempty"`
}

// WorkspacePath is the JSON Schema format of a tool's top-level string
// field that takes a file or a directory in the workspace. The model gives
// its path; when it calls, den copies the file, or packs the directory as
// a tar.zst (a skill bundle's format), and the call's input has a File in
// the field's place, for the caller to download with a CallFile.
const WorkspacePath = source.PathFormat

// The types of a File.
const (
	FileRegular   = "file"
	FileDirectory = "directory" // packed as a tar.zst
)

// File is what a call's input holds in place of the path the model gave
// for a WorkspacePath field: a copy taken when the model called, which the
// caller downloads with a CallFile while the call waits for its result.
type File struct {
	ID     string `json:"file"`   // the file's ID in the turn, for CallFile
	Path   string `json:"path"`   // where it was in the sandbox, such as /workspace/weekly-report
	Type   string `json:"type"`   // FileRegular, or FileDirectory
	Size   int64  `json:"size"`   // bytes, as downloaded
	Digest string `json:"digest"` // sha256:<hex> of the bytes, as downloaded
}

// CallFile downloads a file of a call: Invocation.CallFile. The answer is
// the bytes, application/zstd for a directory and application/octet-stream
// for a file, or a refusal. A call's files can be downloaded until it has
// a result.
type CallFile struct {
	ConversationID string `json:"conversation_id"`
	TurnID         string `json:"turn_id"`
	CallID         string `json:"call_id"` // Call.ID
	File           string `json:"file"`    // File.ID
}

// CallResult is a call's result: Invocation.CallResult.
type CallResult struct {
	ConversationID string `json:"conversation_id"`
	TurnID         string `json:"turn_id"`
	CallID         string `json:"call_id"` // Call.ID
	// Output is the result, checked against the tool's output schema.
	// Empty means the tool returns nothing, which the model reads as "ok".
	Output json.RawMessage `json:"output,omitempty"`
	// Error, if set, means the call failed. The model reads it as is,
	// with secrets removed, so it should say what failed and why.
	Error string `json:"error,omitempty"`
	// Pending means the call was accepted but has not finished, such as a
	// job the source queued: what it asked for may still fail.
	Pending bool `json:"pending,omitempty"`
	// Declined, if set, means a person reviewed the call and said no, so
	// it did not run. The model reads that, the reason, and that it must
	// not do the same another way.
	Declined *Declined `json:"declined,omitempty"`
}

// Declined is a call a person said no to.
type Declined struct {
	Reason string `json:"reason,omitempty"` // in the person's words; optional
}
