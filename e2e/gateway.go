package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/telemetry"
)

// Reply is what the gateway answers one model call with.
type Reply struct {
	Content   string     `json:"content,omitempty"`
	Reasoning string     `json:"reasoning,omitempty"`
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
	// FinishReason is the chunk's finish_reason; "" means "tool_calls"
	// when the reply calls a tool and "stop" otherwise.
	FinishReason string `json:"finish_reason,omitempty"`
	// Status, if set, answers the call with that HTTP status and Error as
	// the error's message instead of a stream, as a gateway refuses a call.
	Status int    `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
	// RetryAfter, with Status, is the answer's Retry-After header, such as
	// a 429's wait in seconds.
	RetryAfter string `json:"retry_after,omitempty"`
	// Control, if set, is sent to the running turn when this call
	// arrives, and the gateway answers once the runtime has answered the
	// control: the control reaches the turn while the model writes. After
	// a stop the gateway does not answer, and waits for the harness to
	// give up the call.
	Control *Control `json:"control,omitempty"`
}

// Control is a control the runner sends a running turn, or, with action
// "turn", another turn it sends the conversation while the turn runs.
type Control struct {
	Action  string   `json:"action"`            // pause, stop, steer, aside or turn
	Content string   `json:"content,omitempty"` // steer: what the user wrote; aside: the question
	Context string   `json:"context,omitempty"` // steer: the user message's Context
	Skills  []string `json:"skills,omitempty"`  // steer: the skills the user chose
	// Attachments, for a steer, are the files the user attached, served
	// at the Gateway as a turn's are.
	Attachments []File `json:"attachments,omitempty"`
	// Meta, for a steer, is the caller's data on its message.
	Meta json.RawMessage `json:"meta,omitempty"`
	// Decisions, for a steer, are decisions on calls that were awaiting.
	Decisions []api.Decision `json:"decisions,omitempty"`
	// OtherTurn names a turn that is not the one running.
	OtherTurn bool `json:"other_turn,omitempty"`
}

// abandonWait is how long the gateway waits, after a stop, for the
// harness to give up the model call.
const abandonWait = 10 * time.Second

// ToolCall is a tool call in a Reply. Input is the arguments as the
// model writes them, a JSON object in a string.
type ToolCall struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Input string `json:"input"`
}

// Request is one model call as the gateway received it: what the model
// would see.
type Request struct {
	Path          string `json:"path"`
	Authorization string `json:"authorization,omitempty"`
	Body          any    `json:"body"`
	// Abandoned means the harness gave up the call before the gateway
	// answered it.
	Abandoned bool `json:"abandoned,omitempty"`
}

// Gateway is a fake OpenAI-compatible Chat Completions gateway. It answers
// each call with the next reply of the script it was given and records
// what it received. It also serves the cases' skill bundles and
// attachments, at /bundles/<sha256 hex>, so den's SKILLS_ORIGINS and
// ATTACHMENT_ORIGINS are the gateway's origin. One case runs at a time.
type Gateway struct {
	// URL is the gateway's origin as den reaches it, such as
	// http://localhost:4000: the runner gives it the bundles' URLs there.
	URL string

	mu       sync.Mutex
	bundles  map[string][]byte // by sha256 hex
	saved    map[string][]byte // workspaces, by conversation/version
	replies  []Reply
	control  func(context.Context, Control) bool // reports whether the runtime took it
	requests []Request
	base     int // the requests of the turns before the current one
}

// reset starts a case: the gateway forgets what it recorded.
func (g *Gateway) reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.requests, g.base = nil, 0
}

// script starts a turn: the gateway answers its model calls with
// replies, in order, and sends their controls with control.
func (g *Gateway) script(replies []Reply, control func(context.Context, Control) bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.replies, g.control, g.base = replies, control, len(g.requests)
}

// recorded returns the requests received since script.
func (g *Gateway) recorded() []Request {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.requests)
}

// Handler serves the gateway at /v1/chat/completions, so den's
// MODEL_BASE_URL is the gateway's address followed by /v1, and the
// skills' bundles at /bundles/.
func (g *Gateway) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/chat/completions", g.complete)
	mux.HandleFunc("GET /bundles/{sum}", g.bundle)
	mux.HandleFunc("GET /workspaces/{conversation}/{version}", g.workspace)
	mux.HandleFunc("PUT /workspaces/{conversation}/{version}", g.workspace)
	mux.HandleFunc("GET /egress/{path...}", egressHost)
	return telemetry.Handler("gateway", mux)
}

// workspaceURL is where the gateway keeps a conversation's version, as a
// caller's bucket does: GET it, or PUT it with its length.
func (g *Gateway) workspaceURL(conversation, version string) string {
	return strings.TrimSuffix(g.URL, "/") + "/workspaces/" + conversation + "/" + version + "?signature=e2e"
}

func (g *Gateway) workspace(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("conversation") + "/" + r.PathValue("version")
	g.mu.Lock()
	defer g.mu.Unlock()
	if r.Method == http.MethodPut {
		if r.ContentLength < 0 {
			http.Error(w, "a PUT needs its length", http.StatusLengthRequired)
			return
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if g.saved == nil {
			g.saved = map[string][]byte{}
		}
		g.saved[key] = data
		return
	}
	data, ok := g.saved[key]
	if !ok {
		http.NotFound(w, r)
		return
	}
	_, _ = w.Write(data)
}

// addBundle serves a bundle, and returns its URL.
func (g *Gateway) addBundle(digest string, data []byte) string {
	sum := strings.TrimPrefix(digest, "sha256:")
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.bundles == nil {
		g.bundles = map[string][]byte{}
	}
	g.bundles[sum] = data
	return strings.TrimSuffix(g.URL, "/") + "/bundles/" + sum
}

// attach serves files as a caller's attachments, and returns them with
// their URLs and digests.
func (g *Gateway) attach(files []File) []api.Attachment {
	out := make([]api.Attachment, 0, len(files))
	for _, f := range files {
		sum := sha256.Sum256([]byte(f.Content))
		digest := "sha256:" + hex.EncodeToString(sum[:])
		out = append(out, api.Attachment{Name: f.Name, URL: g.addBundle(digest, []byte(f.Content)), Digest: digest})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// egressHost answers as every host a turn reaches through the harness's
// egress proxy, which dials the Gateway for each: it names the host and
// the path it was asked for.
func egressHost(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "hello from "+r.Host+"/"+r.PathValue("path")+"\n") //nolint:gosec // plain text, to a test's curl
}

func (g *Gateway) bundle(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	data, ok := g.bundles[r.PathValue("sum")]
	g.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/zstd")
	_, _ = w.Write(data)
}

func (g *Gateway) complete(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var body any
	if err := json.Unmarshal(data, &body); err != nil {
		http.Error(w, "e2e: body is not JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	g.mu.Lock()
	n := len(g.requests)
	g.requests = append(g.requests, Request{Path: r.URL.Path, Authorization: r.Header.Get("Authorization"), Body: body})
	var reply *Reply
	if i := n - g.base; i < len(g.replies) {
		reply = &g.replies[i]
	}
	control := g.control
	g.mu.Unlock()
	if reply == nil {
		// 400, not 5xx, so that den does not retry the call.
		http.Error(w, fmt.Sprintf("e2e: the turn scripts %d model calls, and this is call %d", len(g.replies), n-g.base+1), http.StatusBadRequest)
		return
	}
	if c := reply.Control; c != nil {
		// Not the call's context: a stop makes the harness give up the
		// call, which must not cut off the stop's own answer.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), abandonWait)
		taken := control(ctx, *c)
		cancel()
		if taken && c.Action == api.ActionStop {
			select {
			case <-r.Context().Done():
				g.mu.Lock()
				g.requests[n].Abandoned = true
				g.mu.Unlock()
				return
			case <-time.After(abandonWait):
				// The harness kept the call: answer it, and the outcome
				// shows the call was not given up.
			}
		}
	}
	if reply.Status != 0 {
		w.Header().Set("Content-Type", "application/json")
		if reply.RetryAfter != "" {
			w.Header().Set("Retry-After", reply.RetryAfter)
		}
		w.WriteHeader(reply.Status)
		data, _ := json.Marshal(map[string]any{"error": map[string]any{"message": reply.Error}})
		_, _ = w.Write(data)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	var b bytes.Buffer
	for _, c := range chunks(*reply) {
		data, _ := json.Marshal(c)
		b.WriteString("data: " + string(data) + "\n\n")
	}
	b.WriteString("data: [DONE]\n\n")
	_, _ = w.Write(b.Bytes()) // a runtime that hung up gets nothing more anyway
}

// chunks streams a reply as an OpenAI-compatible gateway does: the
// reasoning, the text, each tool call, the finish reason, and the usage
// last, each in a chunk of its own.
func chunks(r Reply) []map[string]any {
	choice := func(delta map[string]any, finish any) map[string]any {
		if len(delta) > 0 {
			delta["role"] = "assistant"
		}
		return map[string]any{"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}}
	}
	var out []map[string]any
	if r.Reasoning != "" {
		out = append(out, choice(map[string]any{"reasoning_content": r.Reasoning}, nil))
	}
	if r.Content != "" {
		out = append(out, choice(map[string]any{"content": r.Content}, nil))
	}
	for i, c := range r.ToolCalls {
		out = append(out, choice(map[string]any{"tool_calls": []any{map[string]any{
			"index": i, "id": c.ID, "type": "function",
			"function": map[string]any{"name": c.Name, "arguments": c.Input},
		}}}, nil))
	}
	finish := r.FinishReason
	if finish == "" {
		finish = "stop"
		if len(r.ToolCalls) > 0 {
			finish = "tool_calls"
		}
	}
	return append(out,
		choice(map[string]any{}, finish),
		map[string]any{"choices": []any{}, "usage": map[string]any{"prompt_tokens": 100, "completion_tokens": 10, "total_tokens": 110}},
	)
}
