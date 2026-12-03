package agent

// The view is the form of the stored history that the model sees on one
// call. Each view only adds to what the model saw before, so the
// provider's prompt cache keeps working:
//
//   - A user message's Context is put in a <context> block before its
//     Content, and its Memory in a <memory> block before that. The skills
//     it chose are put in a <chosen-skills> block between the context and
//     the content. All three are stored, so the blocks are identical on
//     every turn.
//   - Reasoning is sent back only for the tool loop still in progress:
//     the assistant messages after the user message that started it.
//     Providers that want reasoning sent back only need it there, and
//     some (Anthropic's, with thinking) refuse a tool loop without it. A
//     user message that comes right after tool results is a steer, or a
//     new message after a turn that was paused or stopped; the loop goes
//     on through it. This is the one way a view can differ from an earlier
//     request: the previous loop's reasoning is dropped once a new one
//     starts.
//
//   - For a model that does not see images, each image becomes a line
//     after the message's content that says what it was, so a history
//     from a model that saw them can go on with one that does not.
//
//   - From the newest compaction marker on, the history is the marker's
//     (see Compaction): what came before it is left out, but for the
//     user's messages it kept and its tail.
//
// Nothing else is changed, left out or added.

import "slices"

func view(history []Message, vision bool) []Message {
	history, _ = live(history)
	out := make([]Message, len(history))
	copy(out, history)
	start := -1 // the user message that started the loop in progress
	for i, o := range slices.Backward(out) {
		if o.Role == RoleUser && (i == 0 || out[i-1].Role != RoleTool) {
			start = i
			break
		}
	}
	for i := range out {
		m := &out[i]
		switch {
		case m.Role == RoleUser && (m.Context != "" || len(m.Memory) > 0 || len(m.Skills) > 0):
			if len(m.Skills) > 0 {
				m.Content = withSkills(m.Skills, m.Content)
			}
			if m.Context != "" {
				m.Content = withContext(m.Context, m.Content)
			}
			if len(m.Memory) > 0 {
				m.Content = withMemory(m.Memory, m.Content)
			}
			m.Context, m.Memory, m.Skills = "", nil, nil
		case m.Role == RoleAssistant && i < start:
			m.Reasoning = ""
		default:
			// Everything else is sent as it is stored.
		}
		if len(m.Images) > 0 && !vision {
			m.Content = withoutImages(m.Content, m.Images)
			m.Images = nil
		}
	}
	return out
}
