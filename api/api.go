// Package api is den's HTTP API: the bodies of its requests and the
// events of a turn's stream. The server serves it, and the client package
// calls it.
//
//	POST /v1/turns                                 TurnRequest; 200 then an SSE stream
//	POST /v1/turns/{conversation}/pause|stop|steer ControlRequest; 204
//	POST /v1/turns/{conversation}/calls/{call}     CallResult; 204
//	PUT  /v1/skills/{digest}                       a skill's bundle (tar.zst); 204
//
// A refusal is an Error. A turn names each skill by digest, and may give a
// URL the runtime fetches the bundle from if it lacks it. A skill the
// runtime lacks and does not get from its URL gets the turn a 424 with
// the digests it lacks: the caller uploads them and sends the turn again.
// Each runtime keeps its own bundles, and drops one no turn used for a
// day.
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

// TurnRequest is the body of POST /v1/turns.
type TurnRequest struct {
	ConversationID string          `json:"conversation_id"`
	TurnID         string          `json:"turn_id,omitempty"` // the caller's ID for the turn, which controls and call results must name
	Instructions   string          `json:"instructions"`      // the caller's part of the system prompt
	History        []agent.Message `json:"history"`
	// Sources are the turn's tool sources. Each is a command in the
	// sandbox whose subcommands are its tools. The caller runs every call
	// (see Call), so it sends only the tools this turn may use.
	Sources  []Source  `json:"sources,omitempty"`
	Skills   []Skill   `json:"skills,omitempty"`    // mounted at /skills and listed in the system prompt
	Model    string    `json:"model,omitempty"`     // the model name at the gateway; "" means the runtime's default
	ModelKey string    `json:"model_key,omitempty"` // the gateway key for this turn; "" means the runtime's own
	Deadline time.Time `json:"deadline,omitzero"`   // capped at the runtime's longest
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
	// does a fetch, which gets the turn a 424 as if there were no URL.
	URL string `json:"url,omitempty"`
}

// Error is the body of a refusal.
type Error struct {
	Error string `json:"error"`
	// MissingSkills are the digests a turn names that the runtime does not
	// have and did not get from their URLs (424). Upload them, then send
	// the turn again.
	MissingSkills []string `json:"missing_skills,omitempty"`
}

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
	// out, such as a SKILL.md that names another skill. The turn ran
	// without it.
	SkillErrors map[string]string `json:"skill_errors,omitempty"`
}

// ControlRequest is the body of a turn's pause, stop and steer. TurnID
// must name the turn that is running, so a control meant for a turn that
// has already ended never affects the next one.
type ControlRequest struct {
	TurnID  string `json:"turn_id"`
	Content string `json:"content,omitempty"` // steer: what the user wrote
	Context string `json:"context,omitempty"` // steer: used as the user message's Context
}

// Call is the data of a "call" event: the model called one of the turn's
// tools. Its input has been checked against the tool's input schema. The
// caller runs it and posts a CallResult to
// /v1/turns/{conversation}/calls/{id}; until then, the command in the
// sandbox waits.
type Call struct {
	ID     string          `json:"id"`
	Source string          `json:"source"`
	Tool   string          `json:"tool"`
	Input  json.RawMessage `json:"input"`
}

// CallResult is the body of a call's result.
type CallResult struct {
	TurnID string `json:"turn_id"`
	// Output is the result, checked against the tool's output schema.
	// Empty means the tool returns nothing, which the model reads as "ok".
	Output json.RawMessage `json:"output,omitempty"`
	// Error, if set, means the call failed. The model reads it as is,
	// with secrets removed, so it should say what failed and why.
	Error string `json:"error,omitempty"`
	// Pending means the call was accepted but has not finished, such as a
	// change that waits for approval: what it asked for may still fail.
	Pending bool `json:"pending,omitempty"`
}
