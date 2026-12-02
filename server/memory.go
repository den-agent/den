package server

import (
	"fmt"
	"slices"
	"strings"

	"github.com/den-agent/harness/agent"
)

// newestMemory returns the notes of the history's newest user message,
// the set the model goes by (experiment 0017).
func newestMemory(history []agent.Message) []string {
	for _, m := range slices.Backward(history) {
		if m.Role == agent.RoleUser && !m.Notice {
			return m.Memory
		}
	}
	return nil
}

// memoryProblem says why notes cannot be shown, or "". Only the newest
// user message's notes are checked: an earlier message's were checked
// when its turn ran, perhaps under a larger budget, and a conversation
// stored then still runs. The size counts each note as the model reads
// it, a line that starts with "- ".
func memoryProblem(notes []string, budget int) string {
	size := 0
	for i, n := range notes {
		switch {
		case strings.TrimSpace(n) == "":
			return fmt.Sprintf("memory note %d is empty", i+1)
		case strings.ContainsAny(n, "\r\n"):
			return fmt.Sprintf("memory note %d has a line break: a note is one line", i+1)
		}
		size += len(n) + len("- \n")
	}
	if size > budget {
		return fmt.Sprintf("the memory notes take %.1fKB, over this runtime's %.1fKB: send fewer or shorter notes", float64(size)/1024, float64(budget)/1024)
	}
	return ""
}
