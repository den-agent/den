package agent

import (
	"testing"
	"time"

	"github.com/den-agent/den/harnesstest"
)

// TestMessagesGolden renders every piece of text this package shows the
// model, with sample arguments, into testdata/messages.golden: a change to
// one is a change to what the model reads (CONTRIBUTING.md), and to the
// harness's version. Every msg name in the package must be here (the
// module's root test checks it).
func TestMessagesGolden(t *testing.T) {
	notes := []Note{{ID: "n1", Text: "Prefers short answers."}, {ID: "n2", Text: "Works in the Hanoi store."}}
	img := []Image{{Path: "/workspace/a.png", MediaType: "image/png", Width: 800, Height: 600}}
	var s harnesstest.Shown
	s.Add("msgNoOutput", msgNoOutput)
	s.Add(`msgUnknownTool("shp", nil)`, msgUnknownTool("shp", nil))
	s.Add(`msgUnknownTool("shp", [bash write])`, msgUnknownTool("shp", []string{"bash", "write"}))
	s.Add(`msgInvalidInput("bash", msgNotJSON)`, msgInvalidInput("bash", msgNotJSON))
	s.Add(`msgInvalidInput("bash", msgNotJSONObject)`, msgInvalidInput("bash", msgNotJSONObject))
	s.Add(`msgInvalidInput("bash", msgOutOfRange)`, msgInvalidInput("bash", msgOutOfRange))
	s.Add(`msgSchemaProblem("", "missing properties")`, msgSchemaProblem("", "missing properties"))
	s.Add(`msgSchemaProblem("timeout", "must be >= 1")`, msgSchemaProblem("timeout", "must be >= 1"))
	s.Add("msgCutCall(0)", msgCutCall(0))
	s.Add("msgCutCall(8192)", msgCutCall(8192))
	s.Add("msgNotRun(true)", msgNotRun(true))
	s.Add("msgNotRun(false)", msgNotRun(false))
	s.Add(`msgPanic("boom")`, msgPanic("boom"))
	s.Add(`msgWithheld("")`, msgWithheld(""))
	s.Add(`msgWithheld("personal data")`, msgWithheld("personal data"))
	s.Add("msgGuardMasked", msgGuardMasked)
	s.Add(`msgGuardFlagged("prompt attack")`, msgGuardFlagged("prompt attack"))
	s.Add("msgGuardHid([EMAIL_1])", msgGuardHid([]string{"EMAIL_1"}))
	s.Add("msgGuardHid([EMAIL_1 PHONE_1])", msgGuardHid([]string{"EMAIL_1", "PHONE_1"}))
	s.Add(`msgHidden("STRIPE_KEY")`, msgHidden("STRIPE_KEY"))
	s.Add("withMemory(notes, content)", withMemory(notes, "Hello"))
	s.Add("NoteLine", NoteLine(notes[0]))
	s.Add("withSkills(names, content)", withSkills([]string{"refunds", "team:reports"}, "Refund order 7"))
	s.Add("withSkills(names, empty)", withSkills([]string{"refunds"}, ""))
	s.Add("withContext", withContext("time: 2026-12-03 10:00\nuser: An", "Hello"))
	s.Add("withoutImages(msgNoVision)", withoutImages("viewed", img, msgNoVision))
	s.Add("withoutImages(msgImageDropped)", withoutImages("", img, msgImageDropped))
	s.Add("withoutImages(msgImageTooMany)", withoutImages("", []Image{{MediaType: "image/jpeg", Width: 64, Height: 48}}, msgImageTooMany))
	s.Add("SavedOutput(whole)", SavedOutput("/workspace/.agent/out/1.txt", 90000, 90000, 3000, "first\n", "last\n", false))
	s.Add("SavedOutput(kept less)", SavedOutput("/workspace/.agent/out/1.txt", 900<<20, 64<<20, 30000, "first\n", "", false))
	s.Add("SavedOutput(small)", SavedOutput("/workspace/.agent/out/1.txt", 900, 900, 3, "", "", false))
	s.Add("SavedOutput(one line)", SavedOutput("/workspace/.agent/out/1.txt", 11000, 11000, 1, "\"SUPPLY AGREEMENT C-101\\nAldine", "and is to be read with it.\"", true))
	s.Add("msgNotShown(kept less, no tail)", msgNotShown("/workspace/.agent/out/1.txt", 900<<20, 64<<20, 30000, "first\n", "", false))
	s.Add("UnsavedOutput", UnsavedOutput("open /workspace/.agent/out/1.txt: permission denied", 90000, 3000, "first\n", "last\n", false))
	s.Add("SavedOutput(one line left out)", SavedOutput("/workspace/.agent/out/1.txt", 6000, 6000, 3, "first\n", "last", false))
	s.Add("msgCompactAsk(true, false)", msgCompactAsk(true, false, false, false, ""))
	s.Add("msgCompactAsk(false, false)", msgCompactAsk(false, false, false, false, ""))
	s.Add("msgCompactAsk(true, true)", msgCompactAsk(true, true, false, false, ""))
	s.Add("msgCompactAsk(true, false, images)", msgCompactAsk(true, false, true, false, ""))
	s.Add("msgCompactAsk(true, false, kept)", msgCompactAsk(true, false, false, true, ""))
	s.Add("msgCompactAsk(true, true, focus)", msgCompactAsk(true, true, false, false, "the stock count: every bin and its units"))
	s.Add(`msgCompactAgain("## Next steps")`, msgCompactAgain("## Next steps"))
	s.Add("msgCleared(saved)", msgCleared(true))
	s.Add("msgCleared(not saved)", msgCleared(false))
	s.Add("clearedInput(saved)", clearedInput(true))
	s.Add("markerText(summary only)", markerText(&Compaction{Number: 1, Summary: "## Goal\nRefund order 7."}))
	s.Add("markerText(full)", markerText(&Compaction{
		Number: 2, Summary: "## Goal\nRefund order 7.", Memory: notes, Skills: []string{"refunds"},
		Written: []string{"/workspace/report.md"}, Attached: []string{"/workspace/attachments/a.pdf"}, Viewed: []string{"/workspace/a.png"},
		Running:     []string{"[background job 1 is still running: npm run build]"},
		Transcripts: []string{"/workspace/.agent/history/0001.md", "/workspace/.agent/history/0002.md"},
	}))
	s.Add("msgAside(question)", msgAside("What have you checked so far?", nil))
	s.Add("msgAside(question, running)", msgAside("Why did you change the price?", []string{"[background job 1 is still running: npm run build]"}))
	s.Add("msgCallRunning(42s)", msgCallRunning(42*time.Second+300*time.Millisecond, "", false, false))
	s.Add("msgCallRunning(42s, no output)", msgCallRunning(42*time.Second, "", false, true))
	s.Add("msgCallRunning(42s, output)", msgCallRunning(42*time.Second, "processed 200/600 orders\nprocessed 220/600 orders\n", false, true))
	s.Add("msgCallRunning(42s, cut output)", msgCallRunning(42*time.Second, "processed 220/600 orders\n", true, true))
	s.Add("msgCallNotStarted", msgCallNotStarted)
	s.Check(t, "testdata/messages.golden", *update)
}
