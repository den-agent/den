package sandbox

import (
	"fmt"
	"strings"
	"time"
)

// This file holds every piece of text this package shows the model,
// except for the tool descriptions in tools.go.

func msgExit(code int) string { return fmt.Sprintf("[exit code %d]", code) }

// msgMoved ends the result of a command that outlasted its timeout. It
// goes on as a job, and the model is told when it ends, so it need not
// wait or poll.
// noFile, if set, is why the job's output has no file.
func msgMoved(after time.Duration, job int, file, noFile string) string {
	where := "Its output goes on to " + file + "."
	if file == "" {
		where = msgNoFile(noFile)
	}
	return fmt.Sprintf("[still running after %s, so it went on in the background as job %d. %s "+
		"You are told when it ends, even after you answer, so do not wait for it or check whether it is still running. To stop it: %s]", after, job, where, stopJob(job))
}

// msgStarted is the result of a command started in the background.
func msgStarted(job int, file, noFile string) string {
	where := "Its output goes to " + file + "."
	if file == "" {
		where = msgNoFile(noFile)
	}
	return fmt.Sprintf("[started in the background as job %d. %s "+
		"You are told if it ends during this turn; the end of the turn kills it. To stop it: %s]", job, where, stopJob(job))
}

// msgNoFile is said of a job whose output could not be saved to a file.
func msgNoFile(reason string) string {
	return "Its output could not be saved: " + reason + "."
}

// stopJob is the command that stops job n with all its processes.
func stopJob(n int) string { return fmt.Sprintf("kill -- -$(cat %s/%d.pid)", JobDir, n) }

// msgJobEnded is the notice of a job that ended: its output, then its exit
// code, as a command's result shows them.
func msgJobEnded(job int, command, output string, exit int) string {
	out := fmt.Sprintf("[background job %d ended: %s]\n", job, command)
	if output != "" {
		out += output + "\n"
	}
	return out + msgExit(exit)
}

// msgJobRunning is the notice of a job still running when the user
// writes: the end of its output so far, after a "…" line if earlier
// output is left out.
func msgJobRunning(job int, command, tail string, cut bool) string {
	if tail == "" {
		return fmt.Sprintf("[background job %d is still running, with no output so far: %s]", job, command)
	}
	out := fmt.Sprintf("[background job %d is still running: %s]\n", job, command)
	if cut {
		out += "…\n"
	}
	return out + strings.TrimSuffix(tail, "\n")
}

// msgJobStillRunning is the notice of a job still running, without its
// output (Config.NoProgress).
func msgJobStillRunning(job int, command string) string {
	return fmt.Sprintf("[background job %d is still running: %s]", job, command)
}

// msgJobPaused is the notice of a job that a pause killed.
func msgJobPaused(job int, command string) string {
	return fmt.Sprintf("[background job %d was killed before it ended, because the turn was paused: %s]", job, command)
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

// What view says.
const (
	msgNotImage          = "not an image view reads (PNG, JPEG, GIF or WebP); convert it to one first"
	msgViewTooLarge      = "%s is %dMB; view reads images of at most %dMB"
	msgViewTooManyPixels = "%s is %dx%d, too large to read; make a smaller copy first"
)

// msgViewed is view's result: the file, its size, and the size it is
// shown at when it was downscaled.
func msgViewed(path string, v *viewed) string {
	if v.Width == v.FromW && v.Height == v.FromH {
		return fmt.Sprintf("[viewed %s: %dx%d]", path, v.Width, v.Height)
	}
	return fmt.Sprintf("[viewed %s: %dx%d, shown at %dx%d]", path, v.FromW, v.FromH, v.Width, v.Height)
}

// msgTooManyViews is view's error once a turn has shown its most images.
func msgTooManyViews(n int) string {
	return fmt.Sprintf("this turn has already shown you %d images, the most it shows; answer with what you have seen", n)
}
