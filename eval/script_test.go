package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/den-agent/harness/agent"
)

// step is one reply of a scripted model: some tool calls, or the answer
// that ends the turn.
type step struct {
	calls  []agent.ToolCall
	answer string
}

// use is a step that calls one tool with a JSON input.
func use(tool, input string) step {
	return step{calls: []agent.ToolCall{{Name: tool, Input: input}}}
}

// sh is a step that runs one bash command.
func sh(cmd string) step {
	input, _ := json.Marshal(map[string]string{"command": cmd})
	return use("bash", string(input))
}

// skill is a step that loads skills with the skill tool, one call each.
func skill(names ...string) step {
	var st step
	for _, n := range names {
		input, _ := json.Marshal(map[string]string{"name": n})
		st.calls = append(st.calls, agent.ToolCall{Name: agent.SkillTool, Input: string(input)})
	}
	return st
}

// edit is a step that calls the edit tool with one replacement.
func edit(path, old, repl string) step {
	input, _ := json.Marshal(map[string]string{"path": path, "old_text": old, "new_text": repl})
	return use("edit", string(input))
}

// edits is a step that calls the edit tool with several replacements,
// given as old, new, old, new...
func edits(path string, pairs ...string) step {
	var list []map[string]string
	for i := 0; i+1 < len(pairs); i += 2 {
		list = append(list, map[string]string{"old_text": pairs[i], "new_text": pairs[i+1]})
	}
	input, _ := json.Marshal(map[string]any{"path": path, "edits": list})
	return use("edit", string(input))
}

// write is a step that writes a whole file.
func write(path, content string) step {
	input, _ := json.Marshal(map[string]string{"path": path, "content": content})
	return use("write", string(input))
}

func say(text string) step { return step{answer: text} }

// script is a model that replies with fixed steps, in order. It plays a
// scenario's reference solution, or a wrong one, so that the check can be
// tested without a real model.
type script struct {
	steps []step
	sub   *script // the subagents' model, if it is not this one
	mu    sync.Mutex
	n     int
}

func (s *script) Stream(_ context.Context, _ agent.Request, _ func(agent.Delta)) (agent.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.n >= len(s.steps) {
		return agent.Response{Message: agent.Message{Role: agent.RoleAssistant, Content: "(the script has no more steps)"}}, nil
	}
	st := s.steps[s.n]
	s.n++
	msg := agent.Message{Role: agent.RoleAssistant, Content: st.answer}
	for i, c := range st.calls {
		c.ID = fmt.Sprintf("ref_%d_%d", s.n, i)
		msg.ToolCalls = append(msg.ToolCalls, c)
	}
	return agent.Response{Message: msg}, nil
}
