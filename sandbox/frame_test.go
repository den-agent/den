package sandbox

import (
	"testing"
	"time"
)

func TestResultFrame(t *testing.T) {
	cases := []struct{ text, body, tail string }{
		{"hello\n" + msgExit(0), "hello", msgExit(0)},
		{msgExit(1), "", msgExit(1)},
		{"a\nb\n" + msgMoved(2*time.Minute, 1, "/workspace/.agent/out/1.txt", ""), "a\nb", msgMoved(2*time.Minute, 1, "/workspace/.agent/out/1.txt", "")},
		{msgStarted(2, "/workspace/.agent/out/2.txt", ""), "", msgStarted(2, "/workspace/.agent/out/2.txt", "")},
		{msgStopped, "", msgStopped},
		{"tool failed: no such file", "tool failed: no such file", ""},
		{"[exit code 0]\nmore", "[exit code 0]\nmore", ""},
	}
	for _, c := range cases {
		body, tail := ResultFrame(c.text)
		if body != c.body || tail != c.tail {
			t.Errorf("ResultFrame(%q) = %q, %q; want %q, %q", c.text, body, tail, c.body, c.tail)
		}
	}
}

func TestNoticeFrame(t *testing.T) {
	n := msgJobEnded(1, "go test ./...", "ok  shop\n", 0)
	head, body, tail := NoticeFrame(n)
	if head != "[background job 1 ended: go test ./...]" || body != "ok  shop\n" || tail != msgExit(0) {
		t.Errorf("NoticeFrame(%q) = %q, %q, %q", n, head, body, tail)
	}
	head, body, tail = NoticeFrame(msgJobEnded(2, "make", "", 2))
	if head != "[background job 2 ended: make]" || body != "" || tail != msgExit(2) {
		t.Errorf("no output: %q, %q, %q", head, body, tail)
	}
	if head, body, tail := NoticeFrame("[a notice of another kind]\ntext"); head != "" || tail != "" || body != "[a notice of another kind]\ntext" {
		t.Errorf("another notice: %q, %q, %q", head, body, tail)
	}
}
