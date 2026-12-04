package eval

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/den-agent/harness/agent"
)

// firstRequest is a model that keeps the first request and fails it.
type firstRequest struct {
	mu  sync.Mutex
	req *agent.Request
}

func (f *firstRequest) Stream(_ context.Context, req agent.Request, _ func(agent.Delta)) (agent.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.req == nil {
		f.req = &req
	}
	return agent.Response{}, errors.New("sized")
}

const markerStart = "[the conversation was compacted:"

// compactAsk says whether req asks for a compaction's summary, at the
// size limit or asked for by the turn.
func compactAsk(req agent.Request) bool {
	n := len(req.Messages)
	return n > 0 && strings.Contains(req.Messages[n-1].Content, "will be replaced by a summary you write now")
}

// compact says whether the trial ran with compaction on.
func (o *outcome) compact() bool { return o.compactOn }

// compactions counts the markers a turn added.
func (o *outcome) compactions() int {
	n := 0
	for _, m := range o.messages {
		if m.Compaction != nil {
			n++
		}
	}
	return n
}

// readHistory says whether the model read a compaction's transcript.
func (o *outcome) readHistory() bool {
	for _, c := range o.commands() {
		if strings.Contains(c, ".agent/history") {
			return true
		}
	}
	return false
}

// arms returns a compaction scenario and its arm with compaction off,
// whose reference has no summary to write; one that compacts before its
// first model call also has an arm whose earlier turns a turn that asked
// for it compacts first (experiment 0065).
func arms(sc scenario) []scenario {
	sc.compact = true
	sc.hits = append(slices.Clip(sc.hits), markerStart)
	off := sc
	off.hits = sc.hits[:len(sc.hits)-1]
	off.name += "_off"
	off.compact = false
	off.about = "baseline, compaction off: " + sc.about
	off.solve = withoutSummaries(sc.solve)
	off.wrong = withoutSummaries(sc.wrong)
	if sc.compactAfter >= 0 {
		return []scenario{sc, off}
	}
	asked := sc
	asked.name += "_asked"
	asked.compact, asked.compactNow = false, true
	asked.about = "compacted by a turn that asked for it, before the request came: " + sc.about
	return []scenario{sc, off, asked}
}

// withoutSummaries drops the summary steps of a reference.
func withoutSummaries(steps []step) []step {
	var out []step
	for _, st := range steps {
		if st.answer != summaryStep.answer {
			out = append(out, st)
		}
	}
	return out
}
