package sandbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// edit makes every replacement or none. Each old text is found in the
// file as it was before the call, so one edit's new text never changes
// what another one finds.
//
// Models write LF line breaks, and often get trailing spaces or a curly
// quote wrong. So a file whose lines all end in CRLF is matched as LF and
// written back as CRLF, a byte order mark is kept, and an old text found
// nowhere as it is may still match once those slips are ignored. The
// result then says so.
func edit(path string, edits []Replace) (_ string, loose bool, err error) {
	path = resolve(path)
	if len(edits) == 0 {
		return "", false, errors.New(msgNoEdits)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	text, bom := strings.CutPrefix(string(data), "\uFEFF")
	crlf := strings.Contains(text, "\r\n") && strings.Count(text, "\r\n") == strings.Count(text, "\n")
	if crlf {
		text = strings.ReplaceAll(text, "\r\n", "\n")
	}

	type span struct {
		start, end, i int
		new           string
	}
	spans := make([]span, len(edits))
	for i, e := range edits {
		old, repl := e.Old, e.New
		if crlf {
			old, repl = strings.ReplaceAll(old, "\r\n", "\n"), strings.ReplaceAll(repl, "\r\n", "\n")
		}
		start, end, n, fuzzy := locate(text, old)
		var problem, hint string
		switch {
		case old == "":
			problem = msgEmptyOld
		case old == repl:
			problem = msgSameText
		case n == 0:
			problem, hint = msgOldNotFound(path), missHint(text, old, repl)
		case n > 1:
			problem = msgOldNotUnique(path, n)
		default:
		}
		if problem != "" {
			return "", false, errors.New(msgEditFailed(i, len(edits), problem) + hint)
		}
		loose = loose || fuzzy
		spans[i] = span{start, end, i, repl}
	}
	slices.SortFunc(spans, func(a, b span) int { return a.start - b.start })
	var b strings.Builder
	last := 0
	for k, s := range spans {
		if k > 0 && s.start < spans[k-1].end {
			return "", false, errors.New(msgEditsOverlap(min(s.i, spans[k-1].i), max(s.i, spans[k-1].i)))
		}
		b.WriteString(text[last:s.start])
		b.WriteString(s.new)
		last = s.end
	}
	b.WriteString(text[last:])
	out := b.String()
	if crlf {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	if bom {
		out = "\uFEFF" + out
	}
	if out == string(data) {
		return "", false, errors.New(msgNoChange(path))
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", false, err
	}
	return path, loose, os.WriteFile(path, []byte(out), info.Mode().Perm())
}

// locate finds old in text and returns where the match is and how many
// matches there are. If old is nowhere as it is, it is matched again
// line by line with loose: each line's trailing whitespace dropped and
// typographic quotes, dashes and spaces read as ASCII.
func locate(text, old string) (start, end, n int, fuzzy bool) {
	if old == "" {
		return 0, 0, 0, false
	}
	if n = strings.Count(text, old); n > 0 {
		start = strings.Index(text, old)
		return start, start + len(old), n, false
	}
	if strings.TrimSpace(strings.Map(ascii, old)) == "" {
		return 0, 0, 0, false
	}
	lines := strings.Split(text, "\n")
	offsets := make([]int, len(lines)) // where each line starts in text
	for i := 1; i < len(lines); i++ {
		offsets[i] = offsets[i-1] + len(lines[i-1]) + 1
	}
	// A line's trailing whitespace may differ only where it ends a line,
	// so each line is kept twice: read as ASCII, and also trimmed.
	asc, trim := make([]string, len(lines)), make([]string, len(lines))
	for i, l := range lines {
		asc[i] = strings.Map(ascii, l)
		trim[i] = trimEnd(asc[i])
	}
	want := strings.Split(strings.Map(ascii, old), "\n")
	k := len(want)
	first, last := trimEnd(want[0]), trimEnd(want[k-1])
	at := func(i, r int) int { return offsets[i] + runeOffset(lines[i], r) } // the r-th rune of line i, in text
	runes := utf8.RuneCountInString
	found := func(s, e int) {
		if n == 0 {
			start, end = s, e
		}
		n++
	}
	for i := 0; i+k <= len(lines); i++ {
		if k == 1 {
			// Anywhere in the line, as it is; and, if it ends in
			// whitespace the line lacks, at the end of the line.
			atEnd := -1
			if want[0] != first && strings.HasSuffix(trim[i], first) {
				atEnd = len(trim[i]) - len(first)
			}
			for from := 0; ; {
				j := strings.Index(asc[i][from:], want[0])
				if j < 0 {
					break
				}
				if from+j == atEnd {
					atEnd = -1 // the same place
				}
				r := runes(asc[i][:from+j])
				found(at(i, r), at(i, r+runes(want[0])))
				from += j + len(want[0])
			}
			if atEnd >= 0 {
				found(at(i, runes(trim[i][:atEnd])), at(i, runes(trim[i])))
			}
			continue
		}
		// From the end of the first line to the start of the last. The
		// last line ends where old does, which is the end of the file's
		// line only if old ends in whitespace the line lacks.
		if !strings.HasSuffix(trim[i], first) || !slices.Equal(trim[i+1:i+k-1], trimAll(want[1:k-1])) {
			continue
		}
		var lastEnd int
		switch j := i + k - 1; {
		case strings.HasPrefix(asc[j], want[k-1]):
			lastEnd = runes(want[k-1])
		case want[k-1] != last && trim[j] == last:
			lastEnd = runes(trim[j])
		default:
			continue
		}
		found(at(i, runes(trim[i])-runes(first)), at(i+k-1, lastEnd))
	}
	return start, end, n, n > 0
}

func trimEnd(line string) string { return strings.TrimRight(line, " \t\r") }

func trimAll(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = trimEnd(l)
	}
	return out
}

// ascii reads a typographic quote, dash or space as its ASCII form. It
// maps one rune to one rune, so a position counted in runes is the same in
// the line and in its loose form.
func ascii(r rune) rune {
	switch r {
	case '\u2018', '\u2019', '\u201A', '\u201B':
		return '\''
	case '\u201C', '\u201D', '\u201E', '\u201F':
		return '"'
	case '\u2010', '\u2011', '\u2012', '\u2013', '\u2014', '\u2015', '\u2212':
		return '-'
	case '\u00A0', '\u2002', '\u2003', '\u2004', '\u2005', '\u2006', '\u2007', '\u2008', '\u2009', '\u200A', '\u202F', '\u205F', '\u3000':
		return ' '
	}
	return r
}

// runeOffset is the byte offset of the n-th rune of s.
func runeOffset(s string, n int) int {
	for i := range s {
		if n == 0 {
			return i
		}
		n--
	}
	return len(s)
}

const (
	hintLines     = 20
	hintLineRunes = 200
)

// missHint helps the next try after old was not found, without reading
// the file again: it says that repl is already in the file (the edit was
// likely made before), or shows the lines most like old, numbered as by
// cat -n. Each line of old that occurs in the file, ignoring whitespace,
// votes for where old would start; at least half of them must agree.
func missHint(text, old, repl string) string {
	key := func(line string) string { return strings.Join(strings.Fields(strings.Map(ascii, line)), " ") }
	distinct := func(s string) bool {
		return strings.ContainsFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
	}
	if len(strings.TrimSpace(repl)) >= 20 && strings.Contains(key(text), key(repl)) {
		return "\n" + msgAlreadyThere
	}
	lines := strings.Split(text, "\n")
	positions := map[string][]int{}
	for i, l := range lines {
		if k := key(l); distinct(k) {
			positions[k] = append(positions[k], i)
		}
	}
	want := strings.Split(old, "\n")
	votes := map[int]int{}
	voters := 0
	for off, l := range want {
		k := key(l)
		if !distinct(k) {
			continue
		}
		voters++
		for _, i := range positions[k] {
			votes[i-off]++
		}
	}
	best, count := 0, 0
	for s, c := range votes {
		if c > count || c == count && s < best {
			best, count = s, c
		}
	}
	if count == 0 || count*2 < voters {
		return ""
	}
	from, to := -1, -1
	for off, l := range want {
		i := best + off
		if k := key(l); k != "" && i >= 0 && i < len(lines) && key(lines[i]) == k {
			if from < 0 {
				from = i
			}
			to = i + 1
		}
	}
	to = min(to, from+hintLines)
	var b strings.Builder
	b.WriteString("\n" + msgClosestLines)
	for i := from; i < to; i++ {
		line := lines[i]
		if utf8.RuneCountInString(line) > hintLineRunes {
			line = line[:runeOffset(line, hintLineRunes)] + "…"
		}
		fmt.Fprintf(&b, "\n%6d\t%s", i+1, line)
	}
	return b.String()
}

// prepareEdit turns edit's input into its one form, a list of edits: a
// single old_text and new_text become a list of one. It also repairs two
// slips models make: the list sent as a JSON string, and one edit sent as
// an object instead of a list.
func prepareEdit(input string) string {
	var in map[string]json.RawMessage
	if json.Unmarshal([]byte(input), &in) != nil {
		return input
	}
	raw, ok := in["edits"]
	if !ok {
		old, hasOld := in["old_text"]
		repl, hasNew := in["new_text"]
		if !hasOld || !hasNew {
			return input
		}
		delete(in, "old_text")
		delete(in, "new_text")
		in["edits"], _ = json.Marshal([]map[string]json.RawMessage{{"old_text": old, "new_text": repl}})
		out, err := json.Marshal(in)
		if err != nil {
			return input
		}
		return string(out)
	}
	fixed := raw
	var s string
	if json.Unmarshal(fixed, &s) == nil {
		fixed = json.RawMessage(s)
	}
	var one map[string]any
	if json.Unmarshal(fixed, &one) == nil {
		fixed, _ = json.Marshal([]any{one})
	}
	var list []any
	if string(fixed) == string(raw) || json.Unmarshal(fixed, &list) != nil {
		return input
	}
	raw = fixed
	in["edits"] = raw
	out, err := json.Marshal(in)
	if err != nil {
		return input
	}
	return string(out)
}
