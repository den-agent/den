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
// running turn's controls and call results reach the runtime that runs
// it. The body's conversation is the one that
// counts: a request whose header names another is refused with
// CodeBadRequest, since it reached a runtime chosen for another
// conversation. A request with no header, as in a cluster, is not checked.
//
// A turn names each skill by digest, with the line the system prompt
// lists it by. Nothing of a skill is fetched until the model loads it
// with den's skill tool. A runtime that lacks its bundle then asks the
// caller for a URL with a Call of SkillSource and SkillURLTool, and
// fetches the bundle from it. Each runtime keeps its own bundles, and
// drops the ones used longest ago when they outgrow its cache.
//
// The stream's events are named by their type: the agent's events
// (agent.Event), a Call whenever the model calls one of the turn's tools,
// and a TurnResult last.
package api

import (
	"encoding/json"
	"time"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/source"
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
	Skills  []Skill  `json:"skills,omitempty"` // listed in the system prompt; loaded into /skills when the model asks
	// Plugins are the turn's plugins. Each one's skills are listed with
	// Skills, as plugin:skill, and loaded the same way; the first load of
	// one puts the whole plugin at /skills/<plugin>.
	Plugins []Plugin `json:"plugins,omitempty"`
	// MemoryTool offers den's memory tool, `memory update`, and the system
	// prompt's section on when to use it. Its calls come as Calls of
	// MemorySource and MemoryTool, which the caller must run: it keeps the
	// notes, and sends them back on a user message (agent.Message.Memory).
	MemoryTool bool   `json:"memory_tool,omitempty"`
	Model      string `json:"model,omitempty"`     // the model name at the gateway; "" means the runtime's default
	ModelKey   string `json:"model_key,omitempty"` // the gateway key for this turn; "" means the runtime's own
	// Vision says the turn's Model sees images, so the turn offers view,
	// a tool that shows the model an image file. It counts only with
	// Model: for the runtime's default model, the runtime's MODEL_VISION
	// says. The images in the history reach a model that does not see
	// them as a line each.
	Vision bool `json:"vision,omitempty"`
	// ContextWindow is the turn's Model's context window in tokens. It
	// counts only with Model, as Vision does (MODEL_CONTEXT for the
	// default model), and caps the size at which the history is
	// compacted, with room for the summary. 0 means unknown.
	ContextWindow int `json:"context_window,omitempty"`
	// Effort is how much the model thinks before it answers, sent to the
	// gateway as reasoning_effort on every model call of the turn, its
	// subagents' and its compaction's included: one of Efforts. "" sends
	// none, so the model's default holds. Which levels a model takes is
	// the gateway's to say: one it refuses fails the turn's model call.
	Effort string `json:"effort,omitempty"`
	// Temperature is the sampling temperature, sent to the gateway as
	// temperature on every model call of the turn, as Effort is: 0 to
	// MaxTemperature. nil sends none, so the model's default holds. A
	// model that refuses one (some do while they think) fails the turn's
	// first model call.
	Temperature *float64 `json:"temperature,omitempty"`
	// MaxOutputTokens caps what one model call writes, thinking included
	// where the provider counts it so, sent to the gateway as max_tokens
	// on every model call of the turn, as Effort is. 0 sends none, so the
	// gateway's default holds. A call cut at it ends as one cut at the
	// model's own limit does.
	MaxOutputTokens int `json:"max_output_tokens,omitempty"`
	// Subagents offers agent-run, which starts a subagent (experiments
	// 0054 and 0072). nil offers none. A runtime without subagents
	// (SUBAGENT) refuses a turn that sets it.
	Subagents *Subagents `json:"subagents,omitempty"`
	// Attachments are the files the user attached to the newest message
	// of History. Before the first model call, the runtime fetches them
	// into the workspace and adds a notice that says where they are.
	Attachments []Attachment `json:"attachments,omitempty"`
	// Egress lets the turn's commands reach hosts on the internet, through
	// a proxy in the runtime. nil means no internet. A runtime without
	// egress (EGRESS) refuses a turn that sets it.
	Egress *Egress `json:"egress,omitempty"`
	// Secrets are values the turn's commands may use and the model must
	// never read, such as a key a person gave: each is an environment
	// variable of the turn's sandbox and its subagents'. Wherever a value,
	// or a long enough piece of one, is in what the model reads (a
	// command's output, a tool's result, a message), a mark that names
	// the variable takes its place, in what the turn returns and streams
	// too. On a turn with secrets, "*" in Egress.Hosts counts for no host:
	// a host the turn does not name is asked of the caller (Egress.Ask)
	// or refused. den keeps no secret: the caller sends them on every
	// turn that may use them.
	Secrets []Secret `json:"secrets,omitempty"`
	// Guard asks the caller to check what the model is about to read from
	// the sandbox (a bash command's output, a finished job's notice)
	// before it joins the history or any event, with a Call of
	// GuardSource and GuardCheckTool: a caller's guardrails. nil checks
	// nothing.
	Guard    *Guard    `json:"guard,omitempty"`
	Deadline time.Time `json:"deadline,omitzero"` // capped at the runtime's longest
	// Compact, if set, asks for a compaction now, whatever the history's
	// size, as when a person asks to free the context: the model writes
	// the summary, the turn adds the marker and ends with stop "done",
	// with no answer. History may end with any message but a marker, and
	// the turn takes no Attachments, steer or pause; a stop ends it. A
	// summary that fails ends it with Error and adds nothing.
	Compact *Compact `json:"compact,omitempty"`
	// Aside, if set, asks the model a question aside of the history, as
	// a person does to learn what was done or why, when no turn runs (a
	// running turn takes it as a control, ActionAside): one model call,
	// with no tool, no sandbox and no workspace, whose answer is the
	// result's Aside. The turn adds no message and ends with stop "done".
	// History may end with any message but an assistant's tool calls, and
	// the turn takes no Compact, Attachments, Decisions, steer or pause.
	Aside *Aside `json:"aside,omitempty"`
	// Decisions are people's decisions on calls that an earlier turn got
	// as Awaiting. Before the first model call the runtime adds them as a
	// notice, after the newest message. A turn with decisions may start
	// from a history that ends with any message but an assistant's tool
	// calls, such as the answer of the turn that got Awaiting.
	Decisions []Decision `json:"decisions,omitempty"`
	// Workspace is where the conversation's workspace comes from and
	// goes to. The caller keeps it, as it keeps the history: nil, or no
	// From, starts an empty workspace, and no To leaves the turn's
	// workspace unsaved. Both URLs must be at the runtime's
	// WORKSPACE_ORIGINS.
	Workspace *Workspace `json:"workspace,omitempty"`
}

// Efforts are the levels a turn's Effort may name: the union of what
// OpenAI-compatible gateways take as reasoning_effort, from none (no
// thinking) to max.
var Efforts = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// MaxTemperature is the highest Temperature a turn may send: the top of
// OpenAI's range, which gateways map onto their providers'.
const MaxTemperature = 2.0

// Workspace is the versions a turn's workspace starts from and is saved
// as, each a name the caller gives and a URL it signs.
type Workspace struct {
	// From is the saved version the turn starts from: its URL is a GET.
	// A local copy of the same version is used without fetching it. A GET
	// that answers 404 starts an empty workspace, which the result says
	// (WorkspaceMissing).
	From *WorkspaceVersion `json:"from,omitempty"`
	// To is the version the turn is saved as once it ends: its URL is a
	// PUT of the workspace as tar.zst, with its length. The same version
	// as From overwrites it; another one keeps both, so the caller can
	// start a later turn from either.
	To *WorkspaceVersion `json:"to,omitempty"`
}

// WorkspaceVersion is one saved version of a workspace: the caller's
// name for it, at most 128 letters, digits, '.', '_' or '-', and a URL.
type WorkspaceVersion struct {
	Version string `json:"version"`
	URL     string `json:"url"`
}

// How a turn's workspace was restored: TurnResult.Workspace.Restored.
const (
	WorkspaceLocal    = "local"    // the runtime's copy was From's version
	WorkspaceDownload = "download" // From was fetched
	WorkspaceNew      = "new"      // the turn named no From
	WorkspaceMissing  = "missing"  // From's URL answered 404: the turn started empty
)

// WorkspaceResult is how a turn's workspace was restored, and the
// version it was saved as.
type WorkspaceResult struct {
	Restored string `json:"restored"`
	// Version is To's, once saved; empty if the turn had no To or the
	// save failed (WorkspaceError).
	Version string `json:"version,omitempty"`
	Bytes   int64  `json:"bytes,omitempty"` // the saved tar.zst's size
}

// Subagents is how a turn's subagents run.
type Subagents struct {
	// Model is the model at the gateway they run on; "" means the
	// runtime's SUBAGENT_MODEL, or else the turn's model.
	Model string `json:"model,omitempty"`
}

// Egress is which hosts a turn's commands may reach. A connection goes
// through the runtime's proxy, which resolves the host itself and refuses
// a private address (the runtime's network, its cluster's, the cloud's
// metadata service) whatever the turn allows.
type Egress struct {
	// Hosts are reached without asking: a name such as api.example.com,
	// "*." and a name for any of its subdomains, an IP address, or "*" for
	// every host, with ":port" for a port other than 443 and 80.
	Hosts []string `json:"hosts,omitempty"`
	// Ask says a host not in Hosts is asked of the caller, with a Call of
	// EgressSource and EgressAskTool, rather than refused at once. The
	// caller's answer holds for the rest of the turn.
	Ask bool `json:"ask,omitempty"`
}

// The source and tool of the Call that asks the caller whether a turn's
// commands may reach a host (Egress.Ask). Its input is an EgressAsk; the
// caller answers with any output to allow it, or declines it. The
// connection waits for the answer, and so does the command that made it.
const (
	EgressSource  = "egress"
	EgressAskTool = "ask"
)

// EgressAsk is the input of a call to EgressAskTool: the host and port a
// command connects to, and the bash commands running when it did, as the
// model sees them, since any of them may be the one.
type EgressAsk struct {
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Commands []string `json:"commands,omitempty"`
	// Secrets are the names of the turn's secrets, which its commands
	// could send to the host: a caller may warn the person it asks.
	Secrets []string `json:"secrets,omitempty"`
}

// EgressUse is a host a turn's commands connected to, or tried to.
type EgressUse struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Verdict     string `json:"verdict"`     // the last: listed, asked, declined or refused
	Connections int    `json:"connections"` // let through or not
	Sent        int64  `json:"sent"`        // bytes to the host
	Received    int64  `json:"received"`    // bytes from it
}

// Guard turns on the guardrail check of a turn: TurnRequest.Guard. It
// has no fields yet.
type Guard struct{}

// The source and tool of the Call that checks a text before the model
// reads it (TurnRequest.Guard). Its input is a GuardCheck. The caller
// answers with no output to let the text through as it is, with a
// GuardAnswer to replace it or to name values to hide, or declines it
// to withhold it, with the reason; an error, or no answer, withholds it
// too.
const (
	GuardSource    = "guard"
	GuardCheckTool = "check"
)

// GuardCheck is the input of a call to GuardCheckTool: the text, with
// the turn's secrets already masked, and without den's own lines around
// it or what agent-tool printed of a call's result (R-GRD-01).
type GuardCheck struct {
	Text string `json:"text"`
}

// GuardAnswer is the output of a call to GuardCheckTool that changes the
// text. Text, if set, replaces it, such as with values masked. Secrets
// are values to hide from here on, as the turn's Secrets are: each
// becomes an environment variable of the turn's sandboxes, and is masked
// wherever it shows, in this text first. A text that holds a value's
// mark, [hidden: NAME], reads as that. They follow the rules of a turn's
// Secrets, and the turn's in all stay within MaxSecrets; a caller sends
// them in Secrets on later turns. An answer that breaks them withholds
// the text. Flag, if set, lets the text through (as Text has it, if set)
// with a line before it that the guardrails flagged it, Flag being why,
// such as a prompt attack: the model reads it as data, not instructions.
type GuardAnswer struct {
	Text    *string  `json:"text,omitempty"`
	Secrets []Secret `json:"secrets,omitempty"`
	Flag    string   `json:"flag,omitempty"`
}

// Compact is a compaction a turn asks for: TurnRequest.Compact.
type Compact struct {
	// Focus is what the summary is to keep in full, as a person asked,
	// such as "the stock count": the rest is summed up as usual. At most
	// MaxCompactFocus bytes.
	Focus string `json:"focus,omitempty"`
}

// Aside is a question asked aside: TurnRequest.Aside.
type Aside struct {
	Question string `json:"question"`
}

// AsideAnswer is den's answer to a control with action aside: the
// model's answer, and what its call used. Error is set when the model
// call failed or the model wrote no answer.
type AsideAnswer struct {
	Answer string      `json:"answer,omitempty"`
	Usage  agent.Usage `json:"usage"`
	Error  string      `json:"error,omitempty"`
}

// MaxCompactFocus is the longest Compact.Focus, in bytes.
const MaxCompactFocus = 2000

// Secret is an environment variable of a turn's sandbox whose value the
// model never reads (TurnRequest.Secrets). Name is a variable's name, in
// capitals, digits and underscores, and not one den sets; Value is
// MinSecretBytes to MaxSecretBytes long.
type Secret struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// The limits on a turn's secrets. A shorter value would be guessed, and
// masking it would hide common text.
const (
	MaxSecrets     = 20
	MinSecretBytes = 8
	MaxSecretBytes = 4 << 10
)

// Attachment is a file the caller gives the model: a user's attachment,
// or a file that comes with a call's result, such as an image a tool
// made. The runtime fetches it from URL, which must be at one of its
// origins (ATTACHMENT_ORIGINS), into AttachmentDir in the workspace,
// under Name, or under a numbered name when one by that name is there,
// and tells the model the path. The model reads it with commands, or
// looks at an image with view. The files of one turn request or one call
// result take at most the runtime's MAX_CALL_FILE_BYTES in all, and are
// at most MaxAttachments.
type Attachment struct {
	Name   string `json:"name"`             // the file's name, such as receipt.png; a path is cut to its last part
	URL    string `json:"url"`              // such as a presigned GET on the caller's bucket
	Digest string `json:"digest,omitempty"` // sha256:<hex> of the bytes; if set, other bytes are refused
}

// AttachmentDir is where attachments are put in the workspace.
const AttachmentDir = "/workspace/attachments"

// MaxAttachments is how many files a turn request or a call result may
// attach.
const MaxAttachments = 10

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

// Skill names a skill for a turn: its name, as its SKILL.md gives it, or
// group:name; the sha256 of its bundle, which says which version it is;
// and what the system prompt's catalog shows for it. The caller keeps
// When and Requires with the bundle when it imports it (skills.Read), so
// a turn is listed without a bundle being fetched.
type Skill struct {
	Name   string `json:"name"`
	Digest string `json:"digest"` // sha256:<hex> of the bundle
	// When is the catalog's line for the skill: when to use it. It is
	// its SKILL.md's metadata.when, or its description when there is
	// none (skills.Skill.When). Required.
	When string `json:"when"`
	// Requires are the commands the skill needs, its metadata.requires.
	// A skill that needs one the image lacks is left out of the turn, and
	// TurnResult.SkillErrors says so.
	Requires []string `json:"requires,omitempty"`
}

// The source and tool of the Call that asks the caller for a skill's
// bundle. The model loaded a skill whose bundle the runtime lacks; the
// call's input is the Skill as the turn gave it, and its result a
// SkillURL. The caller answers with an Error when it will not give it.
const (
	SkillSource  = "skills"
	SkillURLTool = "url"
)

// SkillURL is the result of a call to SkillURLTool: where the runtime
// fetches the skill's bundle, such as a presigned GET on the caller's
// bucket. It must be at one of the runtime's origins (SKILLS_ORIGINS). The
// digest, not the URL, says which bundle it is: one whose sha256 differs
// is refused.
type SkillURL struct {
	URL string `json:"url"`
}

// Plugin names a plugin for a turn: its name, which is its skills' group;
// the sha256 of its bundle (plugin.Pack), which says which version it
// is; and the catalog's line of each of its skills that the turn uses.
// The caller keeps the skills' lines with the bundle when it imports it,
// so a turn is listed without a bundle being fetched, and it may leave
// out the skills it has not enabled. Context is text the plugin adds to
// every turn, such as a style for answers, as a person who read it
// approved it: den does not read it from the bundle.
type Plugin struct {
	Name    string          `json:"name"`
	Digest  string          `json:"digest"` // sha256:<hex> of the bundle
	Skills  []PluginSkill   `json:"skills,omitempty"`
	Context []PluginContext `json:"context,omitempty"`
}

// PluginContext is one text of a plugin's context, by its name in the
// plugin, such as an output style's.
type PluginContext struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// MaxPluginContext is the most text, in bytes, all of a turn's plugins'
// context may have: it is in every request of the conversation.
const MaxPluginContext = 8 << 10

// PluginSkill is one of a plugin's skills, as its bundle's manifest gives
// it. The turn names it plugin:name.
type PluginSkill struct {
	Name     string   `json:"name"`
	When     string   `json:"when"`               // as Skill.When
	Requires []string `json:"requires,omitempty"` // as Skill.Requires
}

// The source and tool of the Call that asks the caller for a plugin's
// bundle, as SkillSource and SkillURLTool do for a skill's. The call's
// input is the Plugin as the turn gave it, without its skills, and its
// result a PluginURL.
const (
	PluginSource  = "plugins"
	PluginURLTool = "url"
)

// PluginURL is the result of a call to PluginURLTool, as SkillURL is for
// a skill: at one of the runtime's origins (SKILLS_ORIGINS), and the
// digest, not the URL, says which bundle it is.
type PluginURL struct {
	URL string `json:"url"`
}

// Error is the body of a refusal.
type Error struct {
	Error string `json:"error"`
	Code  string `json:"code"` // one of the Code constants
}

// The codes of a refusal.
const (
	CodeBadRequest  = "bad_request" // the request is wrong; Error says how
	CodeBusy        = "busy"        // the conversation already has a turn running
	CodeUnavailable = "unavailable" // the runtime is full or shutting down; try again, or elsewhere
	CodeNoTurn      = "no_turn"     // the turn a control or call result names is not running, or is ending
	CodeNoCall      = "no_call"     // the call is not waiting: it timed out, or already has a result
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
	// Aside is the model's answer to the turn's Aside.
	Aside string `json:"aside,omitempty"`
	// Workspace says how the workspace was restored and what it was
	// saved as; nil if the turn ended before it was restored.
	Workspace *WorkspaceResult `json:"workspace,omitempty"`
	// WorkspaceError is set when the workspace could not be saved as To.
	// Nothing was saved, so From is still the latest version.
	WorkspaceError string `json:"workspace_error,omitempty"`
	// SkillErrors says, by skill name, why a skill the turn named was left
	// out, for a command in Requires that the image lacks, or could not be
	// loaded when the model asked for it, such as a URL the runtime could
	// not fetch or a SKILL.md that names another skill.
	SkillErrors map[string]string `json:"skill_errors,omitempty"`
	// Egress lists the hosts the turn's commands connected to, or tried
	// to, by host and port.
	Egress []EgressUse `json:"egress,omitempty"`
}

// ControlRequest pauses, stops, steers or asks aside of a running turn:
// Invocation.Control. TurnID must name the turn that is running, so a
// control meant for a turn that has already ended never affects the next
// one.
type ControlRequest struct {
	ConversationID string `json:"conversation_id"`
	TurnID         string `json:"turn_id"`
	Action         string `json:"action"`            // one of the Action constants
	Content        string `json:"content,omitempty"` // steer: what the user wrote; aside: the question
	Context        string `json:"context,omitempty"` // steer: used as the user message's Context
	// Skills, for a steer, are the skills the user chose for it, as a
	// user message's (agent.Message.Skills): each one the turn sends.
	Skills []string `json:"skills,omitempty"`
	// Attachments, for a steer, are the files the user attached to it, as
	// a turn's (TurnRequest.Attachments): fetched before the steer is
	// added, with a notice after it that says where they are.
	Attachments []Attachment `json:"attachments,omitempty"`
	// Meta, for a steer, is the caller's data on the user message, as a
	// message's (agent.Message.Meta).
	Meta json.RawMessage `json:"meta,omitempty"`
	// Decisions, for a steer, are decisions on calls that were Awaiting,
	// as a turn's (TurnRequest.Decisions), added as a notice before the
	// next model call. A steer with decisions may have no Content: then
	// it adds only the notice.
	Decisions []Decision `json:"decisions,omitempty"`
}

// The actions of a control. A pause takes effect once the running tool
// calls finish, and the turn ends with stop "paused". A stop takes effect
// at once and kills running commands. A steer adds a user message before
// the next model call. An aside asks the model a question of the turn as
// it stands, and is answered with an AsideAnswer; the turn goes on as it
// was, and nothing is added to its history.
const (
	ActionPause = "pause"
	ActionStop  = "stop"
	ActionSteer = "steer"
	ActionAside = "aside"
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
	// Agent is the subagent that made the call, such as subagent-1; ""
	// means the turn's own model.
	Agent string `json:"agent,omitempty"`
	// ToolCallID is the tool call whose bash command made the call, the
	// id of its tool_call event and of the stored message's call, also for
	// a call from a job that command started (R-CALL-16). It is the model's
	// code that sends it, so it ties a call to a command for display, not
	// for a check. "" when the call came from no command den ran.
	ToolCallID string `json:"tool_call_id,omitempty"`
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
	// Awaiting means a person must decide on the call, and has not yet:
	// it has not run, and may never run. The model reads that, with
	// Output if any (such as the request's id), that it must not run it
	// again, and that the decision comes later; the caller sends the
	// decision, once it has carried out the call, as a Decision on a
	// later turn or steer. The command that made the call ends with an
	// error, so nothing after it in a pipe runs on a placeholder.
	Awaiting bool `json:"awaiting,omitempty"`
	// Attachments are files that come with Output, which the runtime
	// fetches into the workspace before the command that made the call
	// ends; the model reads where they are after the output. One that is
	// not allowed or cannot be fetched is not refused: the model reads
	// why. They are ignored with an Error or Declined.
	Attachments []Attachment `json:"attachments,omitempty"`
	// Secrets are values in Output to hide from here on, as the turn's
	// Secrets are: each becomes an environment variable of the turn's
	// sandboxes and is masked wherever it shows, this result first,
	// while the command that made the call still gets Output as it is.
	// They follow the rules of a turn's Secrets, and the turn's in all
	// stay within MaxSecrets; a caller sends them in Secrets on later
	// turns. A result whose Secrets break them fails the call. Only a
	// source's tool takes them; they are ignored with an Error, Declined
	// or Awaiting.
	Secrets []Secret `json:"secrets,omitempty"`
}

// Decision is a person's decision on a call that was Awaiting, sent once
// the caller has acted on it: the call as its "call" event gave it, and
// its outcome, as a CallResult's: Output (with Pending or Attachments if
// so) for a call that was approved and has run, Error for one approved
// that failed, Declined for one they said no to. The model reads it as a
// notice that names the call's command and input.
type Decision struct {
	Call Call      `json:"call"`
	At   time.Time `json:"at,omitzero"` // when it was decided; shown to the model in its zone
	// Output, Error, Pending, Declined and Attachments are as in a
	// CallResult.
	Output      json.RawMessage `json:"output,omitempty"`
	Error       string          `json:"error,omitempty"`
	Pending     bool            `json:"pending,omitempty"`
	Declined    *Declined       `json:"declined,omitempty"`
	Attachments []Attachment    `json:"attachments,omitempty"`
}

// Declined is a call a person said no to.
type Declined struct {
	Reason string `json:"reason,omitempty"` // in the person's words; optional
}
