package sandbox

import (
	"fmt"
	"time"
)

// This file holds every piece of text this package shows the model,
// except for the tool descriptions in tools.go.

func msgExit(code int) string { return fmt.Sprintf("[exit code %d]", code) }

func msgTimedOut(after time.Duration) string {
	return fmt.Sprintf("[killed after %s: the command's timeout]", after)
}

const msgCancelled = "[killed: the turn ended]"

// msgStopped is what the model sees for a command that was killed because
// a person stopped the turn. The turn may continue later if it is resumed.
const msgStopped = "[killed: the user stopped the turn]"

func msgWrote(n int, path string) string { return fmt.Sprintf("wrote %d bytes to %s", n, path) }

func msgEdited(path string, n int, loose bool) string {
	out := "edited " + path
	if n > 1 {
		out = fmt.Sprintf("made %d edits to %s", n, path)
	}
	if loose {
		out += ". An old_text matched only once trailing spaces and typographic quotes, dashes and spaces were ignored, so check the result."
	}
	return out
}

const (
	msgEmptyOld     = "old_text is empty"
	msgNoEdits      = "give old_text and new_text, or edits"
	msgEditForms    = "give either old_text and new_text, or edits, not both"
	msgEditHalf     = "old_text and new_text go together: give both"
	msgSameText     = "old_text and new_text are the same"
	msgAlreadyThere = "new_text is already in the file, so this edit may have been made already."
	msgClosestLines = "The lines most like old_text:"
)

func msgNoChange(path string) string {
	return "the edits leave " + path + " as it was, so nothing was written"
}

// msgEditFailed is why edit i failed. With more than one edit it names
// the edit and says that none was made.
func msgEditFailed(i, n int, problem string) string {
	if n == 1 {
		return problem
	}
	return fmt.Sprintf("edit %d of %d: %s. No edit was made.", i+1, n, problem)
}

func msgEditsOverlap(i, j int) string {
	return fmt.Sprintf("edits %d and %d change overlapping text. No edit was made.", i+1, j+1)
}

func msgOldNotFound(path string) string { return "old_text not found in " + path }

func msgOldNotUnique(path string, n int) string {
	return fmt.Sprintf("old_text occurs %d times in %s", n, path)
}
