package agent

import (
	"context"
	"encoding/json"
)

// Role is who wrote a message.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Message is one message in a conversation. Its JSON form is the storage
// format: the caller stores messages and sends them back unchanged on the
// next turn.
type Message struct {
	Role Role `json:"role"`
	// Context holds facts for the turn this user message starts, such as
	// the current time or who the user is. It is stored with the message,
	// and the model sees it in a <context> block before Content (R-CTX-04).
	// Keep Content for what the user typed.
	Context string `json:"context,omitempty"`
	// Memory holds notes the caller kept from earlier conversations: the
	// whole set as of this message, which replaces the set of an earlier
	// message (F-MEM-01). The model sees it in a <memory> block before the
	// <context> block, each note with its id. Who a note belongs to and
	// which notes are sent is the caller's.
	Memory []Note `json:"memory,omitempty"`
	// Skills are the skills the user chose for this message, by name, from
	// the turn's skills, such as one typed as a command: the caller parses
	// the command and sends the names. The model sees a <chosen-skills>
	// block after the <context> block that tells it to read and follow
	// each one. Content may be empty when a message chooses a skill.
	Skills []string `json:"skills,omitempty"`
	// Notice marks a user message the harness wrote, not the user, such
	// as the end of a command that went on in the background. The model
	// reads it as a user message; a caller shows it apart from what the
	// user typed, or not at all.
	Notice bool `json:"notice,omitempty"`
	// Unchecked marks a message Between adds whose text came from where
	// the tools marked Checked read, such as the notice of a job that
	// ended: Config.Check reads it before the history gets it. Never
	// stored.
	Unchecked  bool       `json:"-"`
	Content    string     `json:"content,omitempty"`
	Reasoning  string     `json:"reasoning,omitempty"`    // assistant: the model's thinking
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`   // assistant
	ToolCallID string     `json:"tool_call_id,omitempty"` // tool: the call this answers
	IsError    bool       `json:"is_error,omitempty"`     // tool: Content is an error
	// Images are what the model sees after Content: a tool's, such as an
	// image file it was shown, or a user's. They stay in the history as
	// they are, so the model sees them on every later call.
	Images []Image `json:"images,omitempty"`
	// Meta is the caller's own data on the message, such as the ids of
	// the files a user attached, so it can show the message as the user
	// sent it. It is stored and sent back as it is; the model never sees
	// it.
	Meta json.RawMessage `json:"meta,omitempty"`
	// Usage, on an assistant message, is what the model call that wrote
	// it used. The loop reads the newest one to tell how large the next
	// request is (R-CTX-07); the model never sees it.
	Usage *Usage `json:"usage,omitempty"`
	// Compaction marks a user message the loop added when the history
	// reached its size limit, or the turn asked for it. A request starts
	// from the newest such marker: the messages before it are left out but
	// for those it keeps (see Compaction). It is a notice, and its text is
	// made from these fields when the request is built.
	Compaction *Compaction `json:"compaction,omitempty"`
	// MemoryChange, on the notice of a memory update call that was
	// applied, is what it changed, so a compaction can tell the notes as
	// they are now (F-MEM-02). The model reads the notice, not this.
	MemoryChange *MemoryChange `json:"memory_change,omitempty"`
	// Harness is the version of the harness that ran the model call an
	// assistant message came from (Config.Harness), so a stored
	// conversation says which harness wrote each step. The model never
	// sees it.
	Harness string `json:"harness,omitempty"`
}

// Image is an image the model sees. It is stored whole, downscaled to
// what a model takes, so a caller can show it again too.
type Image struct {
	Path      string `json:"path,omitempty"` // where it came from, such as a file in the workspace
	MediaType string `json:"media_type"`     // image/png or image/jpeg
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Data      []byte `json:"data"`
}

// Note is one of a user message's memory notes. ID is the caller's, which
// the memory tool's calls name to delete it; Text is one line.
type Note struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// ToolCall is one tool call the model made.
type ToolCall struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Input string `json:"input"` // JSON object, as the model wrote it
}

// User returns a user message.
func User(text string) Message { return Message{Role: RoleUser, Content: text} }

// Usage counts the tokens one or more model calls used.
type Usage struct {
	InputTokens  int `json:"input_tokens"` // includes CachedTokens and CacheWriteTokens
	OutputTokens int `json:"output_tokens"`
	CachedTokens int `json:"cached_tokens,omitempty"` // read from the provider's prompt cache
	// CacheWriteTokens were written to the provider's prompt cache, which
	// some providers (Anthropic, Bedrock) bill above other input tokens.
	CacheWriteTokens int `json:"cache_write_tokens,omitempty"`
	ReasoningTokens  int `json:"reasoning_tokens,omitempty"`
}

// Add adds o's counts to u.
func (u *Usage) Add(o Usage) {
	u.InputTokens += o.InputTokens
	u.OutputTokens += o.OutputTokens
	u.CachedTokens += o.CachedTokens
	u.CacheWriteTokens += o.CacheWriteTokens
	u.ReasoningTokens += o.ReasoningTokens
}

// Model makes one model call. The openai package provides an
// OpenAI-compatible implementation (F-MODEL-01). Anything else, such as
// another API or a fake in tests, can implement it too.
type Model interface {
	// Stream passes text and reasoning to delta as they arrive and returns
	// the complete assistant message. If the request does not fit the
	// model's context window, the error wraps ErrContextFull; if the
	// caller's budget is spent, ErrBudgetSpent.
	Stream(ctx context.Context, req Request, delta func(Delta)) (Response, error)
}

// Request is exactly what one model call sends, apart from the wire
// format.
type Request struct {
	System   string
	Messages []Message
	Tools    []ToolSpec
	Effort   string // how much the model thinks, such as "low" or "high"; "" leaves it to the model

	Temperature     *float64 // the sampling temperature; nil leaves it to the model
	MaxOutputTokens int      // the most the call may write; 0 leaves it to the gateway
}

// ToolSpec describes one tool to the model.
type ToolSpec struct {
	Name        string
	Description string
	Schema      []byte // JSON Schema of the input object
}

// Response is the result of one model call.
type Response struct {
	Message Message
	Usage   Usage
	// Truncated means the output token limit cut the response short: its
	// text, or the input of its last tool call, which is then incomplete.
	Truncated bool
}

// Delta is a piece of streamed text or reasoning.
type Delta struct {
	Text      string
	Reasoning string
}
