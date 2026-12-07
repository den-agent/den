package server

import (
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/telemetry"
)

// errNoSandbox is the error of a turn that starts no sandbox, one that
// only asks aside, for anything that would wait for it.
var errNoSandbox = errors.New("a turn that asks aside starts no sandbox")

// asker answers a question asked aside of a running turn: F-CTL-03's
// steps 3 to 5. Before the turn's loop has started, the history is the
// one the turn was sent.
func asker(a *agent.Agent, live *agent.Live, history []agent.Message, env *turnSandbox, running func(context.Context) []string) func(context.Context, string) api.AsideAnswer {
	return func(ctx context.Context, question string) api.AsideAnswer {
		// 3. · R-CTL-07
		peek := func(c agent.ToolCall) (string, bool, bool) {
			sb := env.started()
			if c.Name != "bash" || sb == nil {
				return "", false, false
			}
			return sb.Output(ctx)
		}
		msgs, midStep := live.History(time.Now(), peek)
		if msgs == nil {
			msgs = history
		}
		trace.SpanFromContext(ctx).SetAttributes(telemetry.AsideMidStep.Bool(midStep))
		// 4, 5.
		text, used, err := a.Aside(ctx, msgs, question, running(ctx))
		out := api.AsideAnswer{Answer: text, Usage: used}
		if err != nil {
			out.Error = err.Error() // E4, E5
		}
		return out
	}
}
