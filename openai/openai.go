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
// that ends with the stream. It implements agent.Model.
func (m *Model) Stream(ctx context.Context, req agent.Request, delta func(agent.Delta)) (res agent.Response, err error) {
	ctx, span := telemetry.Start(ctx, strings.TrimSpace("chat "+m.Model),
		semconv.GenAIOperationNameChat, semconv.GenAIRequestModel(m.Model), semconv.ServerAddress(host(m.BaseURL)))
	defer func() {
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
	body := map[string]any{
		"model":          m.Model,
		"messages":       wireMessages(req),
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
	}
	if len(req.Tools) > 0 {
		body["tools"] = wireTools(req.Tools)
	}
	if req.Effort != "" {
		body["reasoning_effort"] = req.Effort
		span.SetAttributes(telemetry.Effort.String(req.Effort))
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

// post sends the request. On a 429, a 5xx or a network error it retries up
// to twice. It only retries before any of the stream has been read.
func (m *Model) post(ctx context.Context, data []byte) (*http.Response, error) {
	client := m.HTTPClient
	if client == nil {
		client = defaultClient
	}
	endpoint := strings.TrimRight(m.BaseURL, "/") + "/chat/completions"
	var lastErr error
	for attempt := range 3 {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * time.Second):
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
				return nil, ctx.Err()
			}
			lastErr = err
			continue
		}
		if resp.StatusCode == http.StatusOK {
			return resp, nil
		}
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		_ = resp.Body.Close()
		lastErr = fmt.Errorf("openai: %s: %s", resp.Status, bytes.TrimSpace(msg))
		if contextFull(resp.StatusCode, msg) {
			return nil, fmt.Errorf("%w: %w", agent.ErrContextFull, lastErr)
		}
		if resp.StatusCode == http.StatusPaymentRequired {
			return nil, fmt.Errorf("%w: %w", agent.ErrBudgetSpent, lastErr)
		}
		if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode < 500 {
			return nil, lastErr
		}
	}
	return nil, lastErr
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

// contextFull reports whether an error response means the request is too
// long for the model's context window. Providers word this differently.
// The phrases below cover OpenAI, DeepSeek, Anthropic's compatible API,
// typeFunction is the type of a tool and of a tool call.
const typeFunction = "function"

// Gemini's compatible API and vLLM; Bifrost passes them through as is.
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

// msgToolImages leads the user message that carries a tool call's images:
// a tool message holds text only.
const msgToolImages = "[the images of tool call %s]"

func wireMessages(req agent.Request) []wireMessage {
	out := make([]wireMessage, 0, 1+len(req.Messages))
	out = append(out, wireMessage{Role: "system", Content: req.System})
	// pending holds the images of the tool results so far, sent as a user
	// message once the step's last result is sent: the results of one
	// step must follow its calls with nothing between them.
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
			content = "error: " + content
		}
		switch {
		case len(m.Images) > 0 && m.Role == agent.RoleTool:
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

func readStream(r io.Reader, delta func(agent.Delta)) (agent.Response, error) {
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
	sc.Buffer(nil, 8<<20)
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
			return agent.Response{Usage: usage}, fmt.Errorf("openai: bad stream chunk: %w", err)
		}
		if c.Error != nil {
			return agent.Response{Usage: usage}, fmt.Errorf("openai: %s", c.Error.Message)
		}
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
				// Fragments of the same call share an index. A fragment
				// without an index starts a new call if it has an ID, and
				// otherwise belongs to the last call.
				var call *agent.ToolCall
				if tc.Index != nil {
					call = byIndex[*tc.Index]
				} else if tc.ID == "" && len(calls) > 0 {
					call = calls[len(calls)-1]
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
		return agent.Response{Usage: usage}, fmt.Errorf("openai: reading stream: %w", err)
	}
	if !done && finish == "" {
		return agent.Response{Usage: usage}, errors.New("openai: stream ended before the response finished")
	}
	msg.Content = text.String()
	msg.Reasoning = reasoning.String()
	for i, c := range calls {
		if c.ID == "" { // IDs must stay unique across the whole history
			c.ID = fmt.Sprintf("call_%d_%d", time.Now().UnixNano(), i)
		}
		msg.ToolCalls = append(msg.ToolCalls, *c)
	}
	return agent.Response{Message: msg, Usage: usage, Truncated: finish == "length"}, nil
}
