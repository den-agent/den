// Package openai provides an agent.Model for OpenAI-compatible Chat
// Completions APIs, such as Bifrost, DeepSeek, OpenRouter and OpenAI.
package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/telemetry"
)

// Model calls an OpenAI-compatible Chat Completions API.
type Model struct {
	BaseURL    string // the URL before /chat/completions, e.g. http://bifrost:8080/v1 or https://api.deepseek.com
	APIKey     string
	Model      string
	Extra      map[string]any // extra request fields, e.g. {"temperature": 0.2}
	HTTPClient *http.Client   // nil means a client whose requests are traced (telemetry.Transport)
}

var defaultClient = &http.Client{Transport: telemetry.Transport(nil)}

// Stream sends req as a streaming chat completion, in a span of its own
// that ends with the stream: F-MODEL-01. It implements agent.Model.
func (m *Model) Stream(ctx context.Context, req agent.Request, delta func(agent.Delta)) (res agent.Response, err error) {
	ctx, span := telemetry.Start(ctx, strings.TrimSpace("chat "+m.Model),
		semconv.GenAIOperationNameChat, semconv.GenAIRequestModel(m.Model), semconv.ServerAddress(host(m.BaseURL)))
	defer func() {
		// 6.
		span.SetAttributes(
			semconv.GenAIUsageInputTokens(res.Usage.InputTokens),
			semconv.GenAIUsageCacheReadInputTokens(res.Usage.CachedTokens),
			semconv.GenAIUsageCacheCreationInputTokens(res.Usage.CacheWriteTokens),
			semconv.GenAIUsageOutputTokens(res.Usage.OutputTokens),
		)
		if err == nil {
			span.SetAttributes(semconv.GenAIResponseFinishReasons(finishReason(res)))
		}
		telemetry.End(span, err)
	}()
	next, first := delta, true
	delta = func(d agent.Delta) {
		if first {
			first = false
			span.AddEvent("first token")
		}
		if next != nil {
			next(d)
		}
	}
	// 1.
	body := map[string]any{
		"model":          m.Model,
		"messages":       wireMessages(req),
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
	}
	if len(req.Tools) > 0 {
		body["tools"] = wireTools(req.Tools)
	}
	// 2. · R-MODEL-04
	if req.Effort != "" {
		body["reasoning_effort"] = req.Effort
		span.SetAttributes(telemetry.Effort.String(req.Effort))
	}
	if req.Temperature != nil {
		body["temperature"] = *req.Temperature
		span.SetAttributes(semconv.GenAIRequestTemperature(*req.Temperature))
	}
	if req.MaxOutputTokens > 0 {
		body["max_tokens"] = req.MaxOutputTokens
		span.SetAttributes(semconv.GenAIRequestMaxTokens(req.MaxOutputTokens))
	}
	maps.Copy(body, m.Extra)
	data, err := json.Marshal(body)
	if err != nil {
		return agent.Response{}, err
	}
	resp, err := m.post(ctx, data)
	if err != nil {
		return agent.Response{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	return readStream(resp.Body, delta)
}

// attempts is how many times a model call is tried; retryWait is how much
// longer each try waits than the one before (R-MODEL-01).
const (
	attempts  = 3
	retryWait = time.Second
)

// maxErrorBody is how much of an error response's body the error keeps.
const maxErrorBody = 4 << 10

// post sends the request: F-MODEL-01's step 3. It retries only before any
// of the stream has been read (R-MODEL-01).
func (m *Model) post(ctx context.Context, data []byte) (*http.Response, error) {
	// 3.
	client := m.HTTPClient
	if client == nil {
		client = defaultClient
	}
	endpoint := strings.TrimRight(m.BaseURL, "/") + "/chat/completions"
	var lastErr error
	limited := false // the last answer was a 429
	var after time.Duration
	for attempt := range attempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err() // E4
			case <-time.After(time.Duration(attempt) * retryWait):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
		if m.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+m.APIKey)
		}
		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err() // E4
			}
			lastErr = err
			continue // A3
		}
		if resp.StatusCode == http.StatusOK {
			return resp, nil
		}
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		_ = resp.Body.Close()
		lastErr = fmt.Errorf("openai: %s: %s", resp.Status, bytes.TrimSpace(msg))
		if contextFull(resp.StatusCode, msg) {
			return nil, fmt.Errorf("%w: %w", agent.ErrContextFull, lastErr) // E1
		}
		if resp.StatusCode == http.StatusPaymentRequired {
			return nil, fmt.Errorf("%w: %w", agent.ErrBudgetSpent, lastErr) // E2
		}
		limited, after = resp.StatusCode == http.StatusTooManyRequests, retryAfter(resp.Header.Get("Retry-After"), time.Now())
		if limited && after > time.Duration(attempts-attempt)*retryWait {
			// E6: longer than the quick tries; the loop waits it out
			return nil, &agent.RateLimitError{RetryAfter: after, Err: lastErr}
		}
		if !limited && resp.StatusCode < 500 {
			return nil, lastErr // E3
		}
		// A3
	}
	if limited {
		return nil, &agent.RateLimitError{RetryAfter: after, Err: lastErr} // E6
	}
	return nil, lastErr // E3
}

// retryAfter reads a Retry-After header: seconds, or an HTTP date. 0 if
// there is none or it cannot be read.
func retryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if s, err := strconv.ParseFloat(v, 64); err == nil {
		if s <= 0 {
			return 0
		}
		return time.Duration(s * float64(time.Second))
	}
	if t, err := http.ParseTime(v); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}

// host is the host of the model's URL, for the span.
func host(baseURL string) string {
	u, err := url.Parse(baseURL)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// finishReason says why a response ended, in the OpenAI words the
// semantic conventions use.
func finishReason(res agent.Response) string {
	switch {
	case res.Truncated:
		return "length"
	case len(res.Message.ToolCalls) > 0:
		return "tool_calls"
	default:
		return "stop"
	}
}

// typeFunction is the type of a tool and of a tool call.
const typeFunction = "function"

// contextFull reports whether an error response means the request is too
// long for the model's context window (R-MODEL-03). The phrases cover
// OpenAI, DeepSeek, Anthropic's compatible API, Gemini's compatible API
// and vLLM; Bifrost passes them through as is.
func contextFull(status int, body []byte) bool {
	if status != http.StatusBadRequest && status != http.StatusRequestEntityTooLarge {
		return false
	}
	low := strings.ToLower(string(body))
	for _, s := range []string{"context_length_exceeded", "maximum context length", "context window", "prompt is too long", "input is too long", "too many tokens", "exceeds the context"} {
		if strings.Contains(low, s) {
			return true
		}
	}
	return false
}

type wireMessage struct {
	Role             string     `json:"role"`
	Content          any        `json:"content"` // nil, a string, or []wirePart`
	ReasoningContent string     `json:"reasoning_content,omitempty"`
	ToolCalls        []wireCall `json:"tool_calls,omitempty"`
	ToolCallID       string     `json:"tool_call_id,omitempty"`
}

type wireCall struct {
	Index    *int   `json:"index,omitempty"`
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments,omitempty"`
	} `json:"function"`
}

// wirePart is a part of a message's content: text, or an image as a data
// URL.
type wirePart struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL *struct {
		URL string `json:"url"`
	} `json:"image_url,omitempty"`
}

func textPart(text string) wirePart { return wirePart{Type: "text", Text: text} }

func imagePart(img agent.Image) wirePart {
	p := wirePart{Type: "image_url", ImageURL: &struct {
		URL string `json:"url"`
	}{"data:" + img.MediaType + ";base64," + base64.StdEncoding.EncodeToString(img.Data)}}
	return p
}

// msgToolImages leads the user message that carries a tool call's images
// (R-MODEL-02).
const msgToolImages = "[the images of tool call %s]"

// wireMessages is a request's messages in the chat format: F-MODEL-01's
// step 1.
func wireMessages(req agent.Request) []wireMessage {
	// 1.
	out := make([]wireMessage, 0, 1+len(req.Messages))
	out = append(out, wireMessage{Role: "system", Content: req.System})
	// pending holds the images of the tool results so far, sent as a user
	// message once the step's last result is sent (R-MODEL-02).
	var pending []wirePart
	flush := func() {
		if len(pending) > 0 {
			out = append(out, wireMessage{Role: "user", Content: pending})
			pending = nil
		}
	}
	for _, m := range req.Messages {
		if m.Role != agent.RoleTool {
			flush()
		}
		w := wireMessage{Role: string(m.Role), ToolCallID: m.ToolCallID, ReasoningContent: m.Reasoning}
		content := m.Content
		if m.IsError {
			content = "error: " + content // A2
		}
		switch {
		case len(m.Images) > 0 && m.Role == agent.RoleTool:
			// A1
			w.Content = content
			pending = append(pending, textPart(fmt.Sprintf(msgToolImages, m.ToolCallID)))
			for _, img := range m.Images {
				pending = append(pending, imagePart(img))
			}
		case len(m.Images) > 0:
			parts := []wirePart{}
			if content != "" {
				parts = append(parts, textPart(content))
			}
			for _, img := range m.Images {
				parts = append(parts, imagePart(img))
			}
			w.Content = parts
		case content != "" || len(m.ToolCalls) == 0:
			w.Content = content
		default: // an assistant message with only tool calls: content is null
		}
		for _, c := range m.ToolCalls {
			var wc wireCall
			wc.ID, wc.Type = c.ID, typeFunction
			wc.Function.Name = c.Name
			wc.Function.Arguments = c.Input
			if strings.TrimSpace(wc.Function.Arguments) == "" {
				wc.Function.Arguments = "{}"
			}
			w.ToolCalls = append(w.ToolCalls, wc)
		}
		out = append(out, w)
	}
	flush()
	return out
}

func wireTools(specs []agent.ToolSpec) []any {
	out := make([]any, len(specs))
	for i, s := range specs {
		params := json.RawMessage(s.Schema)
		if len(params) == 0 {
			params = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		out[i] = map[string]any{"type": typeFunction, "function": map[string]any{
			"name": s.Name, "description": s.Description, "parameters": params,
		}}
	}
	return out
}

type chunk struct {
	Choices []struct {
		Delta struct {
			Content          string     `json:"content"`
			ReasoningContent string     `json:"reasoning_content"` // DeepSeek and most others
			Reasoning        string     `json:"reasoning"`         // OpenRouter
			ToolCalls        []wireCall `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		PromptCacheHit      int `json:"prompt_cache_hit_tokens"`     // DeepSeek
		CacheCreation       int `json:"cache_creation_input_tokens"` // Anthropic's name, kept by LiteLLM
		PromptTokensDetails struct {
			CachedTokens     int `json:"cached_tokens"`
			CacheWriteTokens int `json:"cache_write_tokens"` // LiteLLM, OpenRouter
		} `json:"prompt_tokens_details"`
		CompletionTokensDetails struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// maxLine is the longest line of a stream den reads.
const maxLine = 8 << 20

// readStream reads a streamed reply: F-MODEL-01's steps 4 to 6.
func readStream(r io.Reader, delta func(agent.Delta)) (agent.Response, error) {
	// 4.
	var (
		msg       = agent.Message{Role: agent.RoleAssistant}
		usage     agent.Usage
		text      strings.Builder
		reasoning strings.Builder
		calls     []*agent.ToolCall
		byIndex   = map[int]*agent.ToolCall{}
		finish    string
		done      bool
	)
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, maxLine)
	for sc.Scan() {
		line, ok := strings.CutPrefix(sc.Text(), "data:")
		if !ok {
			continue // blank lines, comments, event: lines
		}
		line = strings.TrimSpace(line)
		if line == "[DONE]" {
			done = true
			break
		}
		var c chunk
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			return agent.Response{Usage: usage}, fmt.Errorf("openai: bad stream chunk: %w", err) // E5
		}
		if c.Error != nil {
			return agent.Response{Usage: usage}, fmt.Errorf("openai: %s", c.Error.Message) // E5
		}
		// 5.
		if u := c.Usage; u != nil {
			usage = agent.Usage{
				InputTokens:      u.PromptTokens,
				OutputTokens:     u.CompletionTokens,
				CachedTokens:     max(u.PromptTokensDetails.CachedTokens, u.PromptCacheHit),
				CacheWriteTokens: max(u.PromptTokensDetails.CacheWriteTokens, u.CacheCreation),
				ReasoningTokens:  u.CompletionTokensDetails.ReasoningTokens,
			}
		}
		for _, ch := range c.Choices {
			d := ch.Delta
			r := d.ReasoningContent + d.Reasoning
			if d.Content != "" || r != "" {
				text.WriteString(d.Content)
				reasoning.WriteString(r)
				delta(agent.Delta{Text: d.Content, Reasoning: r})
			}
			for _, tc := range d.ToolCalls {
				var call *agent.ToolCall
				if tc.Index != nil {
					call = byIndex[*tc.Index]
				} else if tc.ID == "" && len(calls) > 0 {
					call = calls[len(calls)-1] // A4
				}
				if call == nil {
					call = &agent.ToolCall{}
					calls = append(calls, call)
					if tc.Index != nil {
						byIndex[*tc.Index] = call
					}
				}
				if tc.ID != "" {
					call.ID = tc.ID
				}
				call.Name += tc.Function.Name
				call.Input += tc.Function.Arguments
			}
			if ch.FinishReason != "" {
				finish = ch.FinishReason
			}
		}
	}
	if err := sc.Err(); err != nil {
		return agent.Response{Usage: usage}, fmt.Errorf("openai: reading stream: %w", err) // E5
	}
	if !done && finish == "" {
		return agent.Response{Usage: usage}, errors.New("openai: stream ended before the response finished") // E5
	}
	// 6.
	msg.Content = text.String()
	msg.Reasoning = reasoning.String()
	for i, c := range calls {
		if c.ID == "" {
			c.ID = fmt.Sprintf("call_%d_%d", time.Now().UnixNano(), i) // A6
		}
		msg.ToolCalls = append(msg.ToolCalls, *c)
	}
	return agent.Response{Message: msg, Usage: usage, Truncated: finish == "length"}, nil // A5
}
