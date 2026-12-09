package sandbox

import "strings"

// ResultFrame splits a bash result into what the command printed and the
// line the sandbox ends it with (its exit code, or that it went on as a
// job, or was killed). A caller's guardrails check only the output
// (R-GRD-01). A text that does not end with such a line is all body.
func ResultFrame(text string) (body, tail string) {
	i := strings.LastIndexByte(text, '\n')
	last := text[i+1:]
	if !ownLine(last, "[exit code ", "[still running after ", "[started in the background as job ") && last != msgStopped && last != msgCancelled {
		return text, ""
	}
	if i < 0 {
		return "", last
	}
	return text[:i], last
}

// NoticeFrame splits the notice of a job that ended (msgJobEnded) into
// its first line, which names the job and its command, what the job
// printed, and its exit code. A text not of that shape is all body.
func NoticeFrame(text string) (head, body, tail string) {
	first, rest, ok := strings.Cut(text, "\n")
	if !ok || !ownLine(first, "[background job ") {
		return "", text, ""
	}
	i := strings.LastIndexByte(rest, '\n')
	last := rest[i+1:]
	if !ownLine(last, "[exit code ") {
		return "", text, ""
	}
	if i < 0 {
		return first, "", last
	}
	return first, rest[:i], last
}

// ownLine reports whether line has the shape of one of this package's
// lines that start with one of prefixes.
func ownLine(line string, prefixes ...string) bool {
	if !strings.HasSuffix(line, "]") {
		return false
	}
	for _, p := range prefixes {
		if strings.HasPrefix(line, p) {
			return true
		}
	}
	return false
}
