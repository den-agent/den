package agent

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// The most lines and bytes of each part of an excerpt (R-CTX-13).
const (
	excerptLines = 20
	excerptBytes = 1536
)

// Excerpt returns the first lines of start and the last lines of end, for
// SavedOutput. Each part is at most excerptLines lines and excerptBytes
// bytes (R-CTX-13). A line longer than that is cut: head then ends inside it (with no newline), and tail starts
// inside one, which tailCut reports. Neither carries a marker of its own;
// SavedOutput says what is left out between them.
//
// When the whole output is in memory, pass it as start and leave end
// empty; the tail is then taken from whatever follows the head. For a large
// file, pass its first and last few KB as start and end.
func Excerpt(start, end string) (head, tail string, tailCut bool) {
	lines := strings.SplitAfter(start, "\n")
	var b strings.Builder
	used := 0 // bytes of start included in head
	for i, l := range lines {
		if i == excerptLines {
			break
		}
		if used+len(l) > excerptBytes {
			if used == 0 { // a single long line: show its beginning
				c := cut(l, excerptBytes)
				b.WriteString(c)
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
				picked = append(picked, cutStart(l, excerptBytes))
				tailCut = true
			}
			break
		}
		picked = append(picked, l)
		size += len(l)
	}
	var t strings.Builder
	for _, p := range slices.Backward(picked) {
		t.WriteString(p)
	}
	return head, t.String(), tailCut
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
	// A value after "key: " or "key=" is a secret; after a space, only
	// after "bearer", or if it looks like one (see secretLike).
	bearer   = regexp.MustCompile(`(?i)\b(bearer|token|api[_-]?key|password|secret)(["']?\s*[:=]\s*["']?|\s+)([A-Za-z0-9._~+/=-]{8,})`)
	hasDigit = regexp.MustCompile(`\d`)
)

// Redact removes secrets from an error message before the model sees it
// (R-CTX-14): URL query strings, passwords in URLs and DSNs, and values
// that follow words like "token" or "password".
func Redact(s string) string {
	s = urlQuery.ReplaceAllString(s, "$1?REDACTED")
	s = urlPassword.ReplaceAllString(s, "$1:REDACTED@")
	return bearer.ReplaceAllStringFunc(s, func(m string) string {
		g := bearer.FindStringSubmatch(m)
		if strings.TrimSpace(g[2]) == "" && !strings.EqualFold(g[1], "bearer") && !secretLike(g[3]) {
			return m
		}
		return g[1] + g[2] + "REDACTED"
	})
}

// secretLike reports whether a word after "token" or "password" and a
// space looks like a secret rather than a word: 16 characters or more,
// with a digit.
func secretLike(v string) bool { return len(v) >= 16 && hasDigit.MatchString(v) }
