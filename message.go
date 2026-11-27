package agent

import "context"

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Message is one conversation message. Its JSON form is the stored format:
// the caller keeps these and sends them back on the next turn, unchanged.
type Message struct {
	Role Role `json:"role"`
	// Context is facts for the turn this user message opens, such as the
	// time or the staff member. It is stored with the message, and the model
	// reads it in a <context> block in front of Content, so every request
	// stays the one before it plus what is new (the prompt cache depends on
	// that). Keep Content for what the user typed.
	Context    string     `json:"context,omitempty"`
	Content    string     `json:"content,omitempty"`
	Reasoning  string     `json:"reasoning,omitempty"`    // assistant: the model's thinking
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`   // assistant
	ToolCallID string     `json:"tool_call_id,omitempty"` // tool: the call this answers
	IsError    bool       `json:"is_error,omitempty"`     // tool: Content is an error
}

type ToolCall struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Input string `json:"input"` // JSON object, as the model wrote it
}

// User returns a user message.
func User(text string) Message { return Message{Role: RoleUser, Content: text} }

type Usage struct {
	InputTokens     int `json:"input_tokens"` // includes CachedTokens
	OutputTokens    int `json:"output_tokens"`
	CachedTokens    int `json:"cached_tokens,omitempty"`
	ReasoningTokens int `json:"reasoning_tokens,omitempty"`
}

func (u *Usage) Add(o Usage) {
	u.InputTokens += o.InputTokens
	u.OutputTokens += o.OutputTokens
	u.CachedTokens += o.CachedTokens
	u.ReasoningTokens += o.ReasoningTokens
}

// Model makes one model call. The openai package has the OpenAI-compatible
// implementation; anything else (another API, a fake in tests) implements this.
type Model interface {
	// Stream passes text and reasoning to delta as they arrive and returns
	// the complete assistant message. When the request does not fit the
	// model's context window, the error wraps ErrContextFull.
	Stream(ctx context.Context, req Request, delta func(Delta)) (Response, error)
}

// Request is exactly what one model call sends, apart from the wire format.
type Request struct {
	System   string
	Messages []Message
	Tools    []ToolSpec
}

type ToolSpec struct {
	Name        string
	Description string
	Schema      []byte // JSON Schema of the input object
}

type Response struct {
	Message   Message
	Usage     Usage
	Truncated bool // the output token limit cut the answer short
}

type Delta struct {
	Text      string
	Reasoning string
}
