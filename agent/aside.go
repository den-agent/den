package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"

	"github.com/den-agent/den/telemetry"
)

// Live is what a running turn has sent the model so far, and what its
// step is doing, kept so a question can be asked aside while the turn
// goes on (Agent.Aside). Run keeps it up to date when Turn.Live is set.
// Its zero value is ready to use; it is safe for use by several
// goroutines.
type Live struct {
	mu      sync.Mutex
	msgs    []Message // the history as the loop holds it: masked, and only appended to
	step    *Message  // the assistant message whose calls run, masked; nil between steps
	results []Message // the results of step's calls that have finished, in order
	since   time.Time // when the call running now started
}

func (l *Live) setHistory(msgs []Message) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.msgs, l.step, l.results = slices.Clip(msgs), nil, nil
}

func (l *Live) startStep(msg Message) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.step, l.results = &msg, nil
}

func (l *Live) startCall(now time.Time) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.since = now
}

func (l *Live) endCall(result Message) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.results = append(l.results, result)
}

// History is F-CTL-03's step 3: the turn's history as it stands at now,
// to ask a question aside of. While a step's calls run, it ends with
// that step and a result for each of its calls: the real one for each
// that finished, and for the rest one that says the call is still
// running, and for how long, with the end of its output so far when
// peek gives it, or has not started (R-CTL-07); midStep is then true.
// peek, which may be nil, returns the end of a running call's output so
// far, with cut set when earlier output is left out, and ok false when it
// has none to give. History is nil before the turn's loop has started.
func (l *Live) History(now time.Time, peek func(ToolCall) (tail string, cut, ok bool)) (msgs []Message, midStep bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.msgs == nil || l.step == nil {
		return l.msgs, false
	}
	out := slices.Concat(l.msgs, []Message{*l.step}, l.results)
	for i := len(l.results); i < len(l.step.ToolCalls); i++ {
		content := msgCallNotStarted
		if i == len(l.results) {
			var tail string
			var cut, ok bool
			if peek != nil {
				tail, cut, ok = peek(l.step.ToolCalls[i])
			}
			content = msgCallRunning(now.Sub(l.since), tail, cut, ok)
		}
		out = append(out, Message{Role: RoleTool, ToolCallID: l.step.ToolCalls[i].ID, Content: content})
	}
	return out, true
}

// Aside asks the model question aside of history: F-CTL-03's steps 4
// and 5. history is the turn's as it stands (Live.History), or a
// conversation's, as stored, when no turn runs; running are notices of
// what still runs, such as Turn.Running gives. The request is the turn's
// with one notice after history, so it starts as the turn's last request
// did (R-CTL-08). The answer and the question are masked as any message.
// Aside adds nothing to any history.
func (a *Agent) Aside(ctx context.Context, history []Message, question string, running []string) (answer string, used Usage, err error) {
	ctx, span := telemetry.Start(ctx, "aside", telemetry.AsideQuestionBytes.Int(len(question)), telemetry.AsideRunning.Int(len(running)))
	defer func() {
		span.SetAttributes(semconv.GenAIUsageInputTokens(used.InputTokens), semconv.GenAIUsageCacheReadInputTokens(used.CachedTokens),
			semconv.GenAIUsageCacheCreationInputTokens(used.CacheWriteTokens), semconv.GenAIUsageOutputTokens(used.OutputTokens))
		telemetry.End(span, err)
	}()
	// 4.
	if len(history) == 0 {
		return "", used, errors.New("agent: empty history") // E4
	}
	if last := history[len(history)-1]; last.Role == RoleAssistant && len(last.ToolCalls) > 0 {
		return "", used, errors.New("agent: history ends with an assistant's tool calls, which want their results first") // E4
	}
	var res Result
	msgs := a.maskHistory(history, &res)
	masker := a.maskerNow() // with the values a running turn hid
	question, _ = masker.Mask(question)
	running = slices.Clone(running)
	for i := range running {
		running[i], _ = masker.Mask(running[i])
	}
	ask := append(slices.Clip(msgs), Message{Role: RoleUser, Notice: true, Content: msgAside(strings.TrimSpace(question), running)})
	resp, err := a.cfg.Model.Stream(ctx, a.request(ask), func(Delta) {})
	used = resp.Usage
	if err != nil {
		return "", used, err // E5
	}
	// 5.
	answer = strings.TrimSpace(resp.Message.Content)
	if answer == "" {
		return "", used, errors.New("the model wrote no answer") // E5
	}
	answer, _ = masker.Mask(answer)
	return answer, used, nil
}

// msgAside is the notice that asks the model a question aside: what the
// user asked, and what still runs, one notice each.
func msgAside(question string, running []string) string {
	var b strings.Builder
	b.WriteString("[the user asks you a question aside. Your answer is shown to them apart from this conversation and is not kept in it: " +
		"it changes nothing in the work. Answer from what is above, in a few sentences, and do not call a tool. " +
		"Say what is done, what is still running and what has not started, as it stands now. What you mean to do next is a plan, not a result: say it as one.]")
	if len(running) > 0 {
		b.WriteString("\nStill running now:")
		for _, r := range running {
			b.WriteString("\n" + r)
		}
	}
	b.WriteString("\n<question>\n" + question + "\n</question>")
	return b.String()
}

// msgCallRunning is the result an aside sees for the call running now:
// how long it has run and, when output says how far it has got (ok), the
// end of its output so far; cut says earlier output is left out.
func msgCallRunning(d time.Duration, output string, cut, ok bool) string {
	head := fmt.Sprintf("[still running: it started %s ago and has no result yet", d.Round(time.Second))
	switch {
	case !ok:
		return head + "]"
	case output == "":
		return head + ", and no output so far]"
	case cut:
		return head + "; the end of its output so far:]\n…\n" + strings.TrimSuffix(output, "\n")
	default:
		return head + "; its output so far:]\n" + strings.TrimSuffix(output, "\n")
	}
}

// msgCallNotStarted is the result an aside sees for a call of the step
// that waits for the calls before it.
const msgCallNotStarted = "[not started yet: it runs once the calls before it end]"
