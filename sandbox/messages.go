package sandbox

import (
	"fmt"
	"time"
)

// Every sentence this package puts in front of the model is in this file,
// apart from the tools' descriptions in tools.go.

func msgExit(code int) string { return fmt.Sprintf("[exit code %d]", code) }

func msgTimedOut(after time.Duration) string {
	return fmt.Sprintf("[killed after %s: the command's timeout]", after)
}

const msgCancelled = "[killed: the turn ended]"

// msgStopped is what a command killed by a staff member's stop reads like;
// the turn may go on when they resume it.
const msgStopped = "[killed: a staff member stopped the turn]"

func msgWrote(n int, path string) string { return fmt.Sprintf("wrote %d bytes to %s", n, path) }

func msgEdited(path string) string { return "edited " + path }

const msgEmptyOld = "old_text is empty"

func msgOldNotFound(path string) string { return "old_text not found in " + path }

func msgOldNotUnique(path string, n int) string {
	return fmt.Sprintf("old_text occurs %d times in %s", n, path)
}
