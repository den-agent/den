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

// Compaction is what a compaction marker holds (F-CTX-03). The loop adds
// a marker when the history reaches its size limit, and every later
// request starts from the newest one. Nothing stored is rewritten: the
// caller keeps the whole history, and may send only what the newest marker
// still uses, from its Keep messages on.
//
// A request from a marker holds the marker's text (made from the fields
// below), then the Keep messages stored before the marker, then every
// message after it. Everything but Summary is den's, taken from the
// history rather than from what the model wrote, and the next marker
// starts from this one's.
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
	// Window is the most the model's context window can hold, as den
	// learned it: the estimated size of a request the provider refused as
	// too long. Later markers carry it, and it caps the size limit.
	Window int `json:"window,omitempty"`
}

// MemoryChange is what one applied memory update changed.
type MemoryChange struct {
	Delete []string `json:"delete,omitempty"`
	Add    []Note   `json:"add,omitempty"`
}

// compactReserve is the room a compaction leaves below the model's
// context window (R-CTX-07).
const compactReserve = 40000

// keepTailTokens is how much of the last steps a compaction keeps as they
// are; maxFiles is how many of each list of files it names (R-CTX-09).
const (
	keepTailTokens = 20000
	maxFiles       = 50
)

// maxCompactFails is how many compactions in a row may fail in a turn
// before the loop stops trying (R-LOOP-06).
const maxCompactFails = 3

// limit returns the request size at which the loop compacts history, or
// 0 for never (R-CTX-07): COMPACT_AT, capped by the model's window as the
// turn gives it and as the newest marker learned it (R-CTX-17).
func (a *Agent) limit(history []Message) int {
	limit := capLimit(a.cfg.CompactAt, a.cfg.Window)
	if i := lastMarker(history); i >= 0 {
		limit = capLimit(limit, history[i].Compaction.Window)
	}
	return max(limit, 0)
}

// capLimit caps limit, 0 for none, to what a window of w tokens leaves
// room for; w is 0 when it is not known.
func capLimit(limit, w int) int {
	if w <= 0 {
		return limit
	}
	room := max(w-compactReserve, w/2)
	if limit <= 0 || room < limit {
		return room
	}
	return limit
}

// live returns the history as a request sees it, from its newest marker
// on: F-CTX-02's step 1. at is the index in out of the last message the
// marker's summary covers: the marker, or the last step it keeps; -1
// without a marker.
func live(history []Message) (out []Message, at int) {
	i := lastMarker(history)
	if i < 0 {
		return history, -1 // A1
	}
	// 1.
	c := history[i].Compaction
	keep := min(c.Keep, i)
	out = make([]Message, 0, 1+keep+len(history)-i-1)
	out = append(out, Message{Role: RoleUser, Notice: true, Content: markerText(c)})
	// A5 · R-CTX-09: the kept steps' usage counts requests from before the
	// compaction, so a size estimate starts after them.
	out = append(out, history[i-keep:i]...)
	out = append(out, history[i+1:]...)
	return out, keep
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
// F-CTX-03's step 1 (R-CTX-07). With no count from the provider, the whole
// request is estimated.
func (a *Agent) estimate(history []Message) int {
	// 1.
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

// tokens estimates the tokens of text of n bytes (R-CTX-07).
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

// fitShares are the shares of a request's size its copy for the summary
// is cut to, one after another, while the provider says it is too long
// (F-CTX-03 A7).
var fitShares = []int{60, 35, 20}

// compactSummary asks the model for the summary: F-CTX-03's steps 3 and 4
// (R-CTX-08). saved says the caller keeps the full text, asked that the
// turn asked for the compaction, images that the part replaced viewed
// images, and focus what the turn asked it to keep in full. refused says
// the provider has just refused msgs as too long, so the summary is asked
// of a cut copy from the start. cleared is how many results and inputs
// the request the summary came from left out.
// keep is how many of the last messages the marker keeps: they are not
// sent, so the summary covers only what came before them (R-CTX-09).
func (a *Agent) compactSummary(ctx context.Context, msgs []Message, keep int, saved, asked, images, refused bool, focus string) (summary string, cleared int, used Usage, err error) {
	// 3.
	// A8 · R-CTX-09: the steps the marker keeps are not sent, so the
	// summary does not count them.
	msgs = msgs[:len(msgs)-keep]
	sent, cut := msgs, 0
	size := RequestTokens(a.request(msgs))
	if refused {
		// A7
		sent, cleared = a.clearOld(msgs, size*fitShares[0]/100, saved)
		cut = 1
	}
	var again []Message // A4: the first summary and the ask to write it again
	quiet := func(Delta) {}
	for try := 0; ; {
		ask := slices.Concat(sent, []Message{{Role: RoleUser, Notice: true, Content: msgCompactAsk(saved, asked, images, keep > 0, focus)}}, again)
		resp, err := a.cfg.Model.Stream(ctx, a.request(ask), quiet)
		used.Add(resp.Usage)
		if errors.Is(err, ErrContextFull) && cut < len(fitShares) {
			// A7 · R-CTX-17
			sent, cleared = a.clearOld(msgs, size*fitShares[cut]/100, saved)
			cut++
			continue
		}
		if err != nil {
			return "", cleared, used, err // E1
		}
		// 4.
		text := strings.TrimSpace(resp.Message.Content)
		missing := missingHeading(text)
		switch {
		case missing == "":
			return text, cleared, used, nil
		case try > 0 || text == "":
			return "", cleared, used, errors.New("the summary lacks the heading " + missing) // E2
		}
		// A4
		try++
		again = []Message{{Role: RoleAssistant, Content: text}, {Role: RoleUser, Notice: true, Content: msgCompactAgain(missing)}}
	}
}

// clearOld returns a copy of msgs whose request is estimated at no more
// than target tokens, or as close as it gets: from the oldest message a
// request sees on, each tool result, and each tool call input over
// clearInput bytes, is replaced by a line that says it was cleared, and a
// tool result's images are dropped (F-CTX-03 A7). The messages are those
// the summary replaces, so the saved transcript keeps them whole. n is
// how many were cleared.
func (a *Agent) clearOld(msgs []Message, target int, saved bool) (out []Message, n int) {
	out = slices.Clone(msgs)
	size := RequestTokens(a.request(out))
	start := lastMarker(out) + 1
	for i := start; i < len(out) && size > target; i++ {
		m := out[i]
		before := messageTokens(m)
		switch {
		case m.Role == RoleTool && (len(m.Content) > len(msgCleared(saved)) || len(m.Images) > 0):
			m.Content, m.Images = msgCleared(saved), nil
			n++
		case m.Role == RoleAssistant && len(m.ToolCalls) > 0:
			m.ToolCalls = slices.Clone(m.ToolCalls)
			for j, c := range m.ToolCalls {
				if len(c.Input) > clearInput {
					m.ToolCalls[j].Input = clearedInput(saved)
					n++
				}
			}
		default:
			continue
		}
		m.Usage = nil
		out[i] = m
		size += messageTokens(m) - before
	}
	return out, n
}

// clearInput is the size over which clearOld clears a tool call's input.
const clearInput = 1 << 10

func missingHeading(text string) string {
	lines := strings.Split(text, "\n")
	for _, h := range compactHeadings {
		if !slices.ContainsFunc(lines, func(l string) bool { return strings.TrimSpace(l) == h }) {
			return h
		}
	}
	return ""
}

// compact makes the marker for msgs, which the loop estimated at size
// tokens: F-CTX-03's steps 2 to 7. asked says the turn asked for it
// (Turn.Compact), with t.Focus; refused that the provider has just refused
// msgs as too long for the model's window.
func (a *Agent) compact(ctx context.Context, t Turn, msgs []Message, size int, asked, refused bool, emit func(Event)) (marker Message, used Usage, err error) {
	focus := ""
	if asked {
		focus = t.Focus // F-CTX-04 A1 · R-CTX-12
	}
	ctx, span := telemetry.Start(ctx, "compact", telemetry.CompactTokens.Int(size), telemetry.CompactAsked.Bool(asked),
		telemetry.CompactFocusBytes.Int(len(focus)), telemetry.CompactRefused.Bool(refused),
		telemetry.CompactMidTurn.Bool(len(msgs) > 0 && msgs[len(msgs)-1].Role == RoleTool))
	defer func() { telemetry.End(span, err) }()
	emit(Event{Type: EventCompacting}) // 2.
	defer func() {
		e := Event{Type: EventCompacted}
		if err != nil {
			e.Err = err.Error()
		}
		emit(e)
	}()
	limit := a.limit(msgs)
	if refused {
		limit = capLimit(limit, size) // R-CTX-17
	}
	c, old := plan(msgs, limit)
	if refused && (c.Window == 0 || size < c.Window) {
		c.Window = size // R-CTX-17
	}
	// 3.
	// A3: len(c.Viewed) · R-CTX-11
	summary, cleared, used, err := a.compactSummary(ctx, msgs, c.Keep, t.Transcript != nil, asked, len(c.Viewed) > 0, refused, focus)
	span.SetAttributes(telemetry.CompactCleared.Int(cleared))
	if err != nil {
		return Message{}, used, err // E1, E2
	}
	c.Summary, c.Tokens = summary, size
	// 5. · R-CTX-10
	// A5: no Transcript.
	if t.Transcript != nil {
		text, _ := live(old)
		if path, terr := t.Transcript(ctx, c.Number, RenderMessages(view(text, a.cfg.Vision))); terr == nil {
			c.Transcripts = append(c.Transcripts, path)
		} else {
			telemetry.Fail(span, terr) // A6
		}
	}
	// 6.
	if t.Running != nil {
		c.Running = t.Running(ctx)
	}
	// 7.
	marker = Message{Role: RoleUser, Notice: true, Compaction: c}
	span.SetAttributes(telemetry.CompactKeep.Int(c.Keep), telemetry.CompactSkills.Int(len(c.Skills)))
	return marker, used, nil
}

// compactNow runs a turn that only compacts (Turn.Compact): F-CTX-04.
func (a *Agent) compactNow(ctx context.Context, t Turn, emit func(Event)) (Result, error) {
	var res Result
	// 1.
	msgs := a.maskHistory(t.History, &res)
	marker, used, err := a.compact(ctx, t, msgs, a.estimate(msgs), true, false, emit)
	res.Usage = used
	if stop := ctxStop(ctx); stop != "" {
		res.Stop = stop // E1
		return res, nil
	}
	if err != nil {
		return res, err // E2
	}
	// 2.
	res.Hidden += a.masker.maskMessage(&marker) // F-SEC-02 A1
	res.Messages = []Message{marker}
	emit(Event{Type: EventStep, Messages: res.Messages})
	res.Stop = StopDone
	return res, nil
}

// plan works out what a compaction of history keeps, all but the
// summary: F-CTX-03's step 2 (R-CTX-09). limit is the size at which the
// loop compacts, 0 for none. old is the history the marker replaces, as
// stored, ending where the tail starts.
func plan(history []Message, limit int) (c *Compaction, old []Message) {
	// 2.
	budget := func(n int) int {
		if limit <= 0 { // a compaction the turn asked for, with no limit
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
	if prev == nil && s == 0 {
		s = len(history) // A2
	}
	tail := history[s:]
	old = history[:s]
	// What the marker replaces, as a request saw it.
	seen, _ := live(old)

	c = &Compaction{Number: 1, Keep: len(tail)}
	if prev != nil {
		// A1
		c.Number = prev.Number + 1
		c.Transcripts = slices.Clone(prev.Transcripts)
		c.Window = prev.Window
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
// of the part it replaced (Turn.Transcript), as it saved it, so that a
// workspace that lost the file can have it written again (F-CTX-05).
// vision is the turn's, which shows images as the model would see them.
func Transcript(history []Message, i int, vision bool) string {
	c := history[i].Compaction
	old := history[:i-min(c.Keep, i)]
	text, _ := live(old)
	return RenderMessages(view(text, vision))
}
