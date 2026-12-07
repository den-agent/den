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

// edit makes every replacement or none, each old text found in the file
// as it was before the call: F-BOX-05's steps 3 to 5 (R-BOX-13).
func edit(path string, edits []Replace) (_ string, loose bool, err error) {
	// 3.
	path = resolve(path)
	if len(edits) == 0 {
		return "", false, errors.New(msgNoEdits) // E2
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false, err // E2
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
	// 4.
	spans := make([]span, len(edits))
	for i, e := range edits {
		old, repl := e.Old, e.New
		if crlf {
			old, repl = strings.ReplaceAll(old, "\r\n", "\n"), strings.ReplaceAll(repl, "\r\n", "\n")
		}
		start, end, n, fuzzy := locate(text, old)
		var problem, hint string
		switch {
		case old == "": // E3
			problem = msgEmptyOld
		case old == repl: // E3
			problem = msgSameText
		case n == 0: // E4
			problem, hint = msgOldNotFound(path), missHint(text, old, repl)
		case n > 1: // E5
			problem = msgOldNotUnique(path, n)
		default:
		}
		if problem != "" {
			return "", false, errors.New(msgEditFailed(i, len(edits), problem) + hint)
		}
		loose = loose || fuzzy // A1
		spans[i] = span{start, end, i, repl}
	}
	// 5.
	slices.SortFunc(spans, func(a, b span) int { return a.start - b.start })
	var b strings.Builder
	last := 0
	for k, s := range spans {
		if k > 0 && s.start < spans[k-1].end { // E6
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
		return "", false, errors.New(msgNoChange(path)) // E7
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", false, err // E8
	}
	return path, loose, os.WriteFile(path, []byte(out), info.Mode().Perm()) // E8 when it fails
}

// locate finds old in text and returns where the match is and how many
// matches there are; fuzzy says it matched only with loose (F-BOX-05 A1).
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

// The limits of missHint (R-BOX-14).
const (
	hintLines       = 20
	hintLineRunes   = 200
	minAlreadyThere = 20 // the shortest new text missHint looks for in the file
)

// missHint is F-BOX-05 E4 (R-BOX-14). Each line of old that occurs in the
// file, ignoring whitespace, votes for where old would start.
func missHint(text, old, repl string) string {
	key := func(line string) string { return strings.Join(strings.Fields(strings.Map(ascii, line)), " ") }
	distinct := func(s string) bool {
		return strings.ContainsFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
	}
	if len(strings.TrimSpace(repl)) >= minAlreadyThere && strings.Contains(key(text), key(repl)) {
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

// prepareEdit turns edit's input into its one form, a list of edits:
// F-BOX-05's step 1.
func prepareEdit(input string) string {
	// 1.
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
