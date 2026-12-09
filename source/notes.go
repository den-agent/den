package source

// What agent-tool prints after a call's result, on stderr: formats of
// the source's and the tool's names, or of the call's ID. They live here
// so that den knows which text in a command's output is agent-tool's
// (R-GRD-01); agent-tool renders them in its messages.golden.
const (
	// NoteDone and NotePending say a call's outcome when its result does
	// not (R-CALL-03).
	NoteDone    = "%s %s: ok, no result"
	NotePending = "%s %s: accepted, not finished yet"
	// NoteBackground is what a call to a background tool says at once
	// (R-CALL-10).
	NoteBackground = "went on in the background as %s, not finished yet: its result comes after you answer. Do not wait for it, and in your answer, say it is under way, not done; once its result comes, say in a line what it did"
)
