package agent

// The view is the form of the stored history that the model sees on one
// call. Each view only adds to what the model saw before, so the
// provider's prompt cache keeps working:
//
//   - A user message's Context is put in a <context> block before its
//     Content. Context is stored, so the block is identical on every turn.
//   - Reasoning is sent back only for assistant messages after the last
//     user message, which is the tool loop still in progress. Providers
//     that want reasoning sent back only need it there. This is the one
//     way a view can differ from an earlier request: the previous turn's
//     reasoning is dropped once a new turn starts.
//
// Nothing else is changed, left out or added.

func view(history []Message) []Message {
	out := make([]Message, len(history))
	copy(out, history)
	lastUser := -1
	for i := len(out) - 1; i >= 0; i-- {
		if out[i].Role == RoleUser {
			lastUser = i
			break
		}
	}
	for i := range out {
		m := &out[i]
		switch {
		case m.Role == RoleUser && m.Context != "":
			m.Content, m.Context = withContext(m.Context, m.Content), ""
		case m.Role == RoleAssistant && i < lastUser:
			m.Reasoning = ""
		}
	}
	return out
}
