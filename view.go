package agent

// The view is what the model reads of the stored history on one call. It
// only ever adds to what the model read before, so the provider's prompt
// cache keeps working:
//
//   - A user message's Context goes in a <context> block in front of its
//     Content. It is stored, so the block reads the same on every turn.
//   - Reasoning goes back only for assistant messages after the last user
//     message, the tool loop in progress. Providers that need thinking sent
//     back need it only there. This is the one place an earlier request
//     differs: the last turn's reasoning drops out once a new turn starts.
//
// Nothing else is changed, omitted or added.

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
