package sandbox

import (
	"flag"
	"fmt"
	"testing"
	"time"

	"github.com/den-agent/den/harnesstest"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden")

// TestMessagesGolden renders every piece of text this package shows the
// model, with sample arguments, into testdata/messages.golden: a change to
// one is a change to what the model reads (CONTRIBUTING.md), and to the
// harness's version. Every msg name in the package must be here (the
// module's root test checks it). The tool descriptions are in the
// end-to-end cases' requests.
func TestMessagesGolden(t *testing.T) {
	var s harnesstest.Shown
	s.Add("msgExit(1)", msgExit(1))
	s.Add("msgMoved(2m, 1, file)", msgMoved(2*time.Minute, 1, "/workspace/.agent/out/1.txt", ""))
	s.Add("msgMoved(2m, 1, no file)", msgMoved(2*time.Minute, 1, "", "open /workspace/.agent/out/1.txt: permission denied"))
	s.Add("msgNoFile(reason)", msgNoFile("open /workspace/.agent/out/2.txt: permission denied"))
	s.Add("msgStarted(2, file)", msgStarted(2, "/workspace/.agent/out/2.txt", ""))
	s.Add("msgStarted(2, no file)", msgStarted(2, "", "open /workspace/.agent/out/2.txt: permission denied"))
	s.Add(`msgJobEnded(1, "go test", output, 0)`, msgJobEnded(1, "go test ./...", "ok  shop\n", 0))
	s.Add(`msgJobEnded(1, "go test", "", 2)`, msgJobEnded(1, "go test ./...", "", 2))
	s.Add(`msgJobRunning(1, cmd, "", false)`, msgJobRunning(1, "npm run build", "", false))
	s.Add(`msgJobRunning(1, cmd, tail, false)`, msgJobRunning(1, "npm run build", "step 3/9\n", false))
	s.Add(`msgJobRunning(1, cmd, tail, true)`, msgJobRunning(1, "npm run build", "step 8/9\n", true))
	s.Add("msgJobStillRunning(1, cmd)", msgJobStillRunning(1, "npm run build"))
	s.Add(`msgJobPaused(1, cmd)`, msgJobPaused(1, "npm run build"))
	s.Add("msgCancelled", msgCancelled)
	s.Add("msgStopped", msgStopped)
	s.Add("msgWrote(12, path)", msgWrote(12, "/workspace/a.txt"))
	s.Add("msgEdited(path, 1, false)", msgEdited("/workspace/a.txt", 1, false))
	s.Add("msgEdited(path, 3, true)", msgEdited("/workspace/a.txt", 3, true))
	s.Add("msgEmptyOld", msgEmptyOld)
	s.Add("msgNoEdits", msgNoEdits)
	s.Add("msgEditForms", msgEditForms)
	s.Add("msgEditHalf", msgEditHalf)
	s.Add("msgSameText", msgSameText)
	s.Add("msgAlreadyThere", msgAlreadyThere)
	s.Add("msgClosestLines", msgClosestLines)
	s.Add("msgNoChange(path)", msgNoChange("/workspace/a.txt"))
	s.Add("msgEditFailed(0, 1, problem)", msgEditFailed(0, 1, msgOldNotFound("/workspace/a.txt")))
	s.Add("msgEditFailed(1, 3, problem)", msgEditFailed(1, 3, msgOldNotUnique("/workspace/a.txt", 2)))
	s.Add("msgEditsOverlap(0, 2)", msgEditsOverlap(0, 2))
	s.Add("msgOldNotFound(path)", msgOldNotFound("/workspace/a.txt"))
	s.Add("msgOldNotUnique(path, 2)", msgOldNotUnique("/workspace/a.txt", 2))
	s.Add("msgNotImage", msgNotImage)
	s.Add("msgViewTooLarge", fmt.Sprintf(msgViewTooLarge, "/workspace/a.png", 40, 20))
	s.Add("msgViewTooManyPixels", fmt.Sprintf(msgViewTooManyPixels, "/workspace/a.png", 30000, 20000))
	s.Add("msgViewed(path, same size)", msgViewed("/workspace/a.png", &viewed{Width: 800, Height: 600, FromW: 800, FromH: 600}))
	s.Add("msgViewed(path, downscaled)", msgViewed("/workspace/a.png", &viewed{Width: 1568, Height: 1176, FromW: 4000, FromH: 3000}))
	s.Add("msgTooManyViews(20)", msgTooManyViews(20))
	s.Check(t, "testdata/messages.golden", *update)
}
