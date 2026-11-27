package agent

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	excerptLines = 20
	excerptBytes = 1536
)

// Excerpt returns the first lines of start and the last lines of end, at
// most 20 lines and 1.5KB each, for SavedOutput. For a whole output in
// memory, end is "" and the tail comes from what follows the head; for a
// big file, start and end are its first and last few KB.
func Excerpt(start, end string) (head, tail string) {
	lines := strings.SplitAfter(start, "\n")
	var b strings.Builder
	used := 0 // bytes of start that head shows
	for i, l := range lines {
		if i == excerptLines {
			break
		}
		if used+len(l) > excerptBytes {
			if used == 0 { // one long line: show its start
				c := cut(l, excerptBytes)
				b.WriteString(c + "[...]\n")
				used = len(c)
			}
			break
		}
		b.WriteString(l)
		used += len(l)
	}
	head = b.String()
	if end == "" {
		end = start[used:]
	}

	end = strings.TrimSuffix(end, "\n")
	lines = strings.SplitAfter(end, "\n")
	var picked []string
	size := 0
	for i := len(lines) - 1; i >= 0 && len(picked) < excerptLines; i-- {
		l := lines[i]
		if size+len(l) > excerptBytes {
			if len(picked) == 0 {
				picked = append(picked, "[...]"+cutStart(l, excerptBytes))
			}
			break
		}
		picked = append(picked, l)
		size += len(l)
	}
	var t strings.Builder
	for i := len(picked) - 1; i >= 0; i-- {
		t.WriteString(picked[i])
	}
	return head, t.String()
}

// cut returns at most n bytes from the start of s, on a rune boundary.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// cutStart returns at most n bytes from the end of s, on a rune boundary.
func cutStart(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := len(s) - n
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return s[i:]
}

var (
	urlQuery    = regexp.MustCompile(`(\b[a-zA-Z][a-zA-Z0-9+.-]*://[^\s?#"']*)\?[^\s#"']*[^\s#"':,.;)]`)
	urlPassword = regexp.MustCompile(`(\b[a-zA-Z][a-zA-Z0-9+.-]*://[^\s:/@"']+):[^\s/@"']+@`)
	bearer      = regexp.MustCompile(`(?i)\b(bearer|token|api[_-]?key|password|secret)(["']?\s*[:=]\s*["']?|\s+)[A-Za-z0-9._~+/=-]{8,}`)
)

// Redact takes secrets out of an error before the model reads it: URL query
// strings (signed URLs, keys in queries), passwords in URLs and DSNs, and
// values after words like "token" or "password".
func Redact(s string) string {
	s = urlQuery.ReplaceAllString(s, "$1?REDACTED")
	s = urlPassword.ReplaceAllString(s, "$1:REDACTED@")
	return bearer.ReplaceAllString(s, "${1}${2}REDACTED")
}
