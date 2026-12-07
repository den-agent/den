package agent

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/den-agent/harness/telemetry"
)

// Compaction is what a compaction marker holds (experiment 0050). The
// loop adds a marker when the history reaches its size limit: the model
// writes a summary of everything so far, and every later request starts
// from the newest marker. Nothing stored is rewritten: the caller keeps
// the whole history, and may send only what the newest marker still
// uses, from its Keep messages on.
//
// A request from a marker holds the marker's text (made from the fields
// below), then the Keep messages stored before the marker, then every
// message after it. Everything but Summary is den's, taken
// from the history rather than from what the model wrote, and the next
// marker starts from this one's.
type Compaction struct {
	// Number counts the conversation's compactions, from 1.
	Number int `json:"number"`
	// Summary is what the model wrote of the compacted part.
	Summary string `json:"summary"`
	// Keep is how many messages stored right before the marker it keeps
	// as they are: the last steps, which start at a user or an assistant
	// message.
	Keep int `json:"keep,omitempty"`
	// Memory are the memory notes as they were at the compaction: the
	// newest block with every applied change since.
	Memory []Note `json:"memory,omitempty"`
	// Skills are the skills loaded in the compacted part, oldest first,
	// which the model loads again to read them.
	Skills []string `json:"skills,omitempty"`
	// Written, Attached and Viewed are workspace files: those the write
	// and edit tools changed, those attached to the conversation, and the
	// images the model was shown.
	Written  []string `json:"written,omitempty"`
	Attached []string `json:"attached,omitempty"`
	Viewed   []string `json:"viewed,omitempty"`
	// Running is what was still running at the compaction, one notice
	// each: jobs and background calls, whose end still comes.
	Running []string `json:"running,omitempty"`
	// Transcripts are where the compacted parts were saved as text, this
	// compaction's last: each holds what one compaction replaced.
	Transcripts []string `json:"transcripts,omitempty"`
	// Tokens is how large the request was estimated when it was compacted.
	Tokens int `json:"tokens,omitempty"`
}

// MemoryChange is what one applied memory update changed.
type MemoryChange struct {
	Delete []string `json:"delete,omitempty"`
	Add    []Note   `json:"add,omitempty"`
}

// compactReserve is the room a compaction leaves below the model's
// context window: the summary, and a step's growth before the next
// check.
const compactReserve = 40000

// keepTailTokens is how much of the last steps a compaction keeps as they
// are, at most an eighth of a lower limit; maxFiles is how many of each
// list of files it names, the newest.
const (
	keepTailTokens = 20000
	maxFiles       = 50
)

// maxCompactFails is how many compactions in a row may fail in a turn
// before the loop stops trying; only the model's window then ends it.
const maxCompactFails = 3

// limit returns the request size at which the loop compacts, or 0 for
// never.
func (a *Agent) limit() int {
	limit := a.cfg.CompactAt
	if w := a.cfg.Window; w > 0 {
		room := max(w-compactReserve, w/2)
		if limit <= 0 || room < limit {
			limit = room
		}
	}
	return max(limit, 0)
}

// live returns the history as a request sees it, from its newest marker
// on: the marker as a notice, the messages it keeps and those after it.
// at is the marker's index in out: 0, or -1 without a marker.
func live(history []Message) (out []Message, at int) {
	i := lastMarker(history)
	if i < 0 {
		return history, -1
	}
	c := history[i].Compaction
	keep := min(c.Keep, i)
	out = make([]Message, 0, 1+keep+len(history)-i-1)
	out = append(out, Message{Role: RoleUser, Notice: true, Content: markerText(c)})
	out = append(out, history[i-keep:i]...)
	out = append(out, history[i+1:]...)
	return out, at
}

func lastMarker(history []Message) int {
	for i, m := range slices.Backward(history) {
		if m.Compaction != nil {
			return i
		}
	}
	return -1
}

// estimate returns how many tokens a request with history would take:
// the newest model call's input and output since the last marker, as the
// provider counted them, plus an estimate of every message after it. With
// no count, the whole request is estimated.
func (a *Agent) estimate(history []Message) int {
	req := a.request(history)
	_, at := live(history)
	for j := len(req.Messages) - 1; j > at; j-- {
		if u := req.Messages[j].Usage; u != nil && req.Messages[j].Role == RoleAssistant {
			n := u.InputTokens + u.OutputTokens
			for _, m := range req.Messages[j+1:] {
				n += messageTokens(m)
			}
			return n
		}
	}
	return RequestTokens(req)
}

// RequestTokens estimates the tokens of a request as the loop does when it
// has no count from the provider: a token for every three bytes, and an
// image by its size.
func RequestTokens(r Request) int {
	size := len(r.System)
	for _, s := range r.Tools {
		size += len(s.Name) + len(s.Description) + len(s.Schema)
	}
	n := tokens(size)
	for _, m := range r.Messages {
		n += messageTokens(m)
	}
	return n
}

// tokens estimates the tokens of text of n bytes: one for every three,
// more than most text takes, so a compaction comes early rather than late.
func tokens(n int) int { return (n + 2) / 3 }

func messageTokens(m Message) int {
	size := len(m.Content) + len(m.Reasoning) + len(m.Context) + 8
	for _, c := range m.ToolCalls {
		size += len(c.Name) + len(c.Input) + len(c.ID)
	}
	for _, nt := range m.Memory {
		size += len(nt.Text) + len(nt.ID) + 6
	}
	n := tokens(size)
	for _, img := range m.Images {
		n += img.Width*img.Height/750 + 1 // about what providers count for an image
	}
	if m.Compaction != nil {
		n += tokens(len(markerText(m.Compaction)))
	}
	return n
}

// compactSummary asks the model for the summary: the request as it is,
// with the instruction after it, so the provider's cache holds. It asks
// once more if a heading is missing. saved says the caller keeps the
// full text, asked that the turn asked for the compaction, and focus what
// the turn asked it to keep in full, which the ask then says.
func (a *Agent) compactSummary(ctx context.Context, msgs []Message, saved, asked, images bool, focus string) (string, Usage, error) {
	var used Usage
	ask := append(slices.Clip(msgs), Message{Role: RoleUser, Notice: true, Content: msgCompactAsk(saved, asked, images, focus)})
	quiet := func(Delta) {}
	for try := 0; ; try++ {
		resp, err := a.cfg.Model.Stream(ctx, a.request(ask), quiet)
		used.Add(resp.Usage)
		if err != nil {
			return "", used, err
		}
		text := strings.TrimSpace(resp.Message.Content)
		missing := missingHeading(text)
		switch {
		case missing == "":
			return text, used, nil
		case try > 0 || text == "":
			return "", used, errors.New("the summary lacks the heading " + missing)
		}
		ask = append(ask, Message{Role: RoleAssistant, Content: text}, Message{Role: RoleUser, Notice: true, Content: msgCompactAgain(missing)})
	}
}

func missingHeading(text string) string {
	lines := strings.Split(text, "\n")
	for _, h := range compactHeadings {
		if !slices.ContainsFunc(lines, func(l string) bool { return strings.TrimSpace(l) == h }) {
			return h
		}
	}
	return ""
}

// compact makes the marker for msgs: the summary, and what den keeps.
// asked says the turn asked for it (Turn.Compact), with t.Focus.
func (a *Agent) compact(ctx context.Context, t Turn, msgs []Message, size int, asked bool, emit func(Event)) (marker Message, used Usage, err error) {
	focus := ""
	if asked {
		focus = t.Focus
	}
	ctx, span := telemetry.Start(ctx, "compact", telemetry.CompactTokens.Int(size), telemetry.CompactAsked.Bool(asked),
		telemetry.CompactFocusBytes.Int(len(focus)))
	defer func() { telemetry.End(span, err) }()
	emit(Event{Type: EventCompacting})
	defer func() {
		e := Event{Type: EventCompacted}
		if err != nil {
			e.Err = err.Error()
		}
		emit(e)
	}()
	c, old := plan(msgs, a.limit())
	summary, used, err := a.compactSummary(ctx, msgs, t.Transcript != nil, asked, len(c.Viewed) > 0, focus)
	if err != nil {
		return Message{}, used, err
	}
	c.Summary, c.Tokens = summary, size
	if t.Transcript != nil {
		text, _ := live(old)
		if path, terr := t.Transcript(ctx, c.Number, RenderMessages(view(text, a.cfg.Vision))); terr == nil {
			c.Transcripts = append(c.Transcripts, path)
		} else {
			telemetry.Fail(span, terr) // the marker goes without it
		}
	}
	if t.Running != nil {
		c.Running = t.Running(ctx)
	}
	marker = Message{Role: RoleUser, Notice: true, Compaction: c}
	span.SetAttributes(telemetry.CompactKeep.Int(c.Keep), telemetry.CompactSkills.Int(len(c.Skills)))
	return marker, used, nil
}

// compactNow runs a turn that only compacts (Turn.Compact).
func (a *Agent) compactNow(ctx context.Context, t Turn, emit func(Event)) (Result, error) {
	var res Result
	msgs := a.maskHistory(t.History, &res)
	marker, used, err := a.compact(ctx, t, msgs, a.estimate(msgs), true, emit)
	res.Usage = used
	if stop := ctxStop(ctx); stop != "" {
		res.Stop = stop
		return res, nil
	}
	if err != nil {
		return res, err
	}
	res.Hidden += a.masker.maskMessage(&marker)
	res.Messages = []Message{marker}
	emit(Event{Type: EventStep, Messages: res.Messages})
	res.Stop = StopDone
	return res, nil
}

// plan works out what a compaction of history keeps, all but the summary:
// the tail, the user's messages, and the state den reads from the
// history. limit is the size at which the loop compacts, 0 for none. old is the history the marker replaces, as stored, ending
// where the tail starts.
func plan(history []Message, limit int) (c *Compaction, old []Message) {
	budget := func(n int) int {
		if limit <= 0 { // no limit: a compaction the turn asked for
			return n
		}
		return min(n, max(limit/8, 1))
	}
	p := lastMarker(history)
	var prev *Compaction
	if p >= 0 {
		prev = history[p].Compaction
	}

	// The tail: the newest messages within its budget, after the last
	// marker, starting at a user or an assistant message.
	s, used := len(history), 0
	for s > p+1 {
		n := messageTokens(history[s-1])
		if used+n > budget(keepTailTokens) {
			break
		}
		used += n
		s--
	}
	for s < len(history) && history[s].Role == RoleTool {
		s++
	}
	if prev == nil && s == 0 { // all of it fits the tail: keep none of it
		s = len(history)
	}
	tail := history[s:]
	old = history[:s]
	// What the marker replaces, as a request saw it.
	seen, _ := live(old)

	c = &Compaction{Number: 1, Keep: len(tail)}
	if prev != nil {
		c.Number = prev.Number + 1
		c.Transcripts = slices.Clone(prev.Transcripts)
	}

	// The notes as they are now: the last marker's, which counted its
	// tail, with what came after it.
	c.Memory = notesNow(prev, history[p+1:])
	c.Skills = loadedSkills(prev, seen, tail)
	c.Written, c.Attached, c.Viewed = files(prev, seen)
	return c, old
}

// notesNow returns the memory notes as they are after msgs: the newest
// block, with every applied change since.
func notesNow(prev *Compaction, msgs []Message) []Note {
	var notes []Note
	if prev != nil {
		notes = slices.Clone(prev.Memory)
	}
	for _, m := range msgs {
		if m.Role == RoleUser && len(m.Memory) > 0 {
			notes = slices.Clone(m.Memory)
		}
		if ch := m.MemoryChange; ch != nil {
			notes = slices.DeleteFunc(notes, func(n Note) bool {
				return slices.Contains(ch.Delete, n.ID) || slices.ContainsFunc(ch.Add, func(a Note) bool { return a.ID == n.ID })
			})
			notes = append(notes, ch.Add...)
		}
	}
	return notes
}

// loadedSkills returns the skills the marker names: those loaded before
// the tail, which it replaces. A skill loaded again in the tail is in the
// tail.
func loadedSkills(prev *Compaction, seen, tail []Message) []string {
	var list []string
	if prev != nil {
		list = slices.Clone(prev.Skills)
	}
	for _, name := range skillLoads(seen) {
		list = append(slices.DeleteFunc(list, func(o string) bool { return o == name }), name)
	}
	for _, name := range skillLoads(tail) {
		list = slices.DeleteFunc(list, func(o string) bool { return o == name })
	}
	return list
}

// skillLoads returns the skills msgs loaded, in order.
func skillLoads(msgs []Message) []string {
	failed := map[string]bool{}
	for _, m := range msgs {
		if m.Role == RoleTool && m.IsError {
			failed[m.ToolCallID] = true
		}
	}
	var out []string
	for _, m := range msgs {
		for _, call := range m.ToolCalls {
			if call.Name != SkillTool || failed[call.ID] {
				continue
			}
			var in struct {
				Name string `json:"name"`
			}
			if json.Unmarshal([]byte(call.Input), &in) == nil && in.Name != "" {
				out = append(out, in.Name)
			}
		}
	}
	return out
}

// attachedPath finds the paths an attachment notice gives.
var attachedPath = regexp.MustCompile(`/workspace/attachments/[^\s,\]]+`)

// files returns the files the marker names: those written or edited,
// attached, and the images viewed, each list without repeats and the
// newest last.
func files(prev *Compaction, seen []Message) (written, attached, viewed []string) {
	if prev != nil {
		written, attached, viewed = slices.Clone(prev.Written), slices.Clone(prev.Attached), slices.Clone(prev.Viewed)
	}
	add := func(list []string, path string) []string {
		list = slices.DeleteFunc(list, func(p string) bool { return p == path })
		return append(list, path)
	}
	failed := map[string]bool{}
	for _, m := range seen {
		if m.Role == RoleTool && m.IsError {
			failed[m.ToolCallID] = true
		}
	}
	for _, m := range seen {
		for _, call := range m.ToolCalls {
			if (call.Name != "write" && call.Name != "edit") || failed[call.ID] {
				continue
			}
			var in struct {
				Path string `json:"path"`
			}
			if json.Unmarshal([]byte(call.Input), &in) == nil && in.Path != "" {
				written = add(written, in.Path)
			}
		}
		if m.Notice {
			for _, path := range attachedPath.FindAllString(m.Content, -1) {
				attached = add(attached, path)
			}
		}
		for _, img := range m.Images {
			if img.Path != "" {
				viewed = add(viewed, img.Path)
			}
		}
	}
	newest := func(list []string) []string { return list[max(len(list)-maxFiles, 0):] }
	return newest(written), newest(attached), newest(viewed)
}

// Transcript returns what the compaction at history[i], a marker, saved
// of the part it replaced (Turn.Transcript), as it saved it: so a caller
// whose workspace lost the file can write it again from the history.
// vision is the turn's, which shows images as the model would see them.
func Transcript(history []Message, i int, vision bool) string {
	c := history[i].Compaction
	old := history[:i-min(c.Keep, i)]
	text, _ := live(old)
	return RenderMessages(view(text, vision))
}
