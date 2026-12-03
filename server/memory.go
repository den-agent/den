package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/source"
)

// noteID is what a memory note's id may be: short, so the model copies it
// right, and plain, so it reads the same in a note's line and in a call.
var noteID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,16}$`)

// maxNote is the most characters a note may have (experiment 0019).
const maxNote = 200

// newestMemory returns the notes of the history's newest user message,
// the set the model goes by (experiment 0017).
func newestMemory(history []agent.Message) []agent.Note {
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
// it, a line with its id.
func memoryProblem(notes []agent.Note, budget int) string {
	seen := map[string]bool{}
	for i, n := range notes {
		switch {
		case !noteID.MatchString(n.ID):
			return fmt.Sprintf("memory note %d: an id must be 1 to 16 letters, digits, _ or -", i+1)
		case seen[n.ID]:
			return fmt.Sprintf("two memory notes have the id %q", n.ID)
		case strings.TrimSpace(n.Text) == "":
			return fmt.Sprintf("memory note %q is empty", n.ID)
		case strings.ContainsAny(n.Text, "\r\n"):
			return fmt.Sprintf("memory note %q has a line break: a note is one line", n.ID)
		case utf8.RuneCountInString(n.Text) > maxNote:
			return fmt.Sprintf("memory note %q has %d characters, over %d", n.ID, utf8.RuneCountInString(n.Text), maxNote)
		}
		seen[n.ID] = true
	}
	if size := agent.MemoryBytes(notes); size > budget {
		return fmt.Sprintf("the memory notes take %.1fKB, over this runtime's %.1fKB: send fewer or shorter notes", float64(size)/1024, float64(budget)/1024)
	}
	return ""
}

// memoryTool is den's memory tool (experiment 0018). den writes its
// schemas and what the model reads of it; the caller runs its calls.
var memoryTool = source.Tool{
	Name:    api.MemoryTool,
	Summary: "Delete notes kept for later conversations by id, and add new ones, in one call.",
	Description: "Changes the notes kept for later conversations, which come in a <memory> block with their ids. " +
		"A note is changed by deleting it and adding the new one. The whole call is applied, or declined, at once. " +
		"The result gives the ids of the added notes, in the order of add.",
	InputSchema: json.RawMessage(`{"type":"object","properties":{` +
		`"delete":{"type":"array","description":"Ids of the notes to delete","items":{"type":"string","pattern":"^[A-Za-z0-9_-]{1,16}$"}},` +
		`"add":{"type":"array","description":"New notes, one line each","items":{"type":"string","maxLength":` + strconv.Itoa(maxNote) + `,"pattern":"^[^\\r\\n]*\\S[^\\r\\n]*$"}}` +
		`},"additionalProperties":false}`),
	// The output's ids are checked as the next message's will be, so a
	// caller that gives longer ones finds out on its first call.
	OutputSchema: json.RawMessage(`{"type":"object","properties":{"added":{"type":"array","items":{"type":"string","pattern":"^[A-Za-z0-9_-]{1,16}$"}}},"required":["added"]}`),
	// Keeping notes is beside the work: the model goes on, and a caller may
	// take its time, or ask a person, without holding the turn (0020).
	Background: true,
}

// withMemoryTool adds den's memory source to a turn's sources, for a turn
// that asks for it. A caller's source may not take its name.
func withMemoryTool(list []api.Source, on bool) (out []api.Source, problem string) {
	if !on {
		return list, ""
	}
	if slices.ContainsFunc(list, func(s api.Source) bool { return s.Name == api.MemorySource }) {
		return nil, fmt.Sprintf("source %q: the name is den's memory tool's, which this turn asks for", api.MemorySource)
	}
	return append(slices.Clone(list), api.Source{Name: api.MemorySource, Tools: []source.Tool{memoryTool}}), ""
}

// memorySection returns the system prompt's section on when to use the
// memory tool, or "" for a turn without it. It depends only on whether
// the turn has the tool, so it is the same on every turn that does.
func memorySection(sources []*opened) string {
	if !slices.ContainsFunc(sources, func(o *opened) bool { return o.name == api.MemorySource }) {
		return ""
	}
	return render("memory.tmpl", map[string]any{"Cmd": api.MemorySource + " " + api.MemoryTool, "MaxNote": maxNote})
}

// memoryChange is what a memory update call changed, for the notice of
// its end, or nil if it was not applied: a compaction tells the notes as
// they are now from it (experiment 0050).
func memoryChange(input string, out outcome) *agent.MemoryChange {
	if out.status != http.StatusOK || out.pending {
		return nil
	}
	var in struct {
		Delete []string `json:"delete"`
		Add    []string `json:"add"`
	}
	var res struct {
		Added []string `json:"added"`
	}
	if json.Unmarshal([]byte(input), &in) != nil || json.Unmarshal(out.output, &res) != nil || len(res.Added) != len(in.Add) {
		return nil
	}
	ch := &agent.MemoryChange{Delete: in.Delete}
	for i, text := range in.Add {
		ch.Add = append(ch.Add, agent.Note{ID: res.Added[i], Text: text})
	}
	if len(ch.Delete) == 0 && len(ch.Add) == 0 {
		return nil
	}
	return ch
}
