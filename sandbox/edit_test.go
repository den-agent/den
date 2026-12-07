package sandbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F-BOX-05 3, 4, 5, A1, E3, E4, E5, E7.
func TestEditMatching(t *testing.T) {
	const fn = "func total(items []Item) int {\n\tsum := 0\n\tfor _, it := range items {\n\t\tsum += it.Price\n\t}\n\treturn sum\n}\n"
	for _, c := range []struct {
		name     string
		file     string
		edits    []Replace
		want     string // the file after the edit, if it succeeds
		loose    bool
		problems []string // what the error says, if it fails
	}{
		{name: "crlf", file: "a\r\nb\r\nc\r\n", edits: []Replace{{"a\nb", "x\ny"}}, want: "x\r\ny\r\nc\r\n"},
		{name: "mixed endings stay", file: "a\r\nb\nc\n", edits: []Replace{{"b\nc", "d"}}, want: "a\r\nd\n"},
		{name: "bom", file: "\uFEFFhello world\n", edits: []Replace{{"hello", "hi"}}, want: "\uFEFFhi world\n"},
		{name: "trailing spaces", file: "foo  \nbar\nend\n", edits: []Replace{{"foo\nbar", "baz"}}, want: "baz\nend\n", loose: true},
		{name: "curly quotes", file: "say(\u201Chi\u201D) \u2014 ok\n", edits: []Replace{{`say("hi") - ok`, `say('hi')`}}, want: "say('hi')\n", loose: true},
		{name: "loose within a line", file: "x = \u2018a\u2019; y = 1\n", edits: []Replace{{"'a'", `"a"`}}, want: "x = \"a\"; y = 1\n", loose: true},
		{name: "trailing space only at a line end", file: "count = 10\n", edits: []Replace{{"count = 1 ", "count = 2 "}}, problems: []string{"old_text not found in"}},
		{name: "trailing space at the line end", file: "count = 1\nx\n", edits: []Replace{{"count = 1 ", "count = 2"}}, want: "count = 2\nx\n", loose: true},
		{name: "last line runs on", file: "a  \nfoobar\n", edits: []Replace{{"a\nfoo ", "b\nbaz "}}, problems: []string{"old_text not found in"}},
		{name: "last line with spaces at its end", file: "a  \nfoo\nz\n", edits: []Replace{{"a\nfoo ", "b\nbaz"}}, want: "b\nbaz\nz\n", loose: true},
		{name: "exact wins", file: "a \na\n", edits: []Replace{{"a\n", "b\n"}}, want: "a \nb\n"}, //nolint:dupword // the repeat is the case
		{name: "loose not unique", file: "x \ny\nx \ny\n", edits: []Replace{{"x\ny", "z"}}, problems: []string{"old_text occurs 2 times in"}},
		{name: "two edits against the original", file: "a b\n", edits: []Replace{{"a", "b"}, {"b\n", "c\n"}}, want: "b c\n"},
		{name: "same text", file: "a\n", edits: []Replace{{"a", "a"}}, problems: []string{"old_text and new_text are the same"}},
		{name: "empty old text", file: "a\n", edits: []Replace{{"", "x"}}, problems: []string{"old_text is empty"}},
		{name: "no change", file: "x\u2019s\n", edits: []Replace{{"x's", "x\u2019s"}}, problems: []string{"as it was, so nothing was written"}},
		{
			name:  "closest lines",
			file:  fn,
			edits: []Replace{{"\tsum := 0\n\tfor _, it := range items {\n\t\tsum += it.Cost\n\t}", "\tsum := 1"}},
			problems: []string{
				"old_text not found in",
				"The lines most like old_text:\n     2\t\tsum := 0\n     3\t\tfor _, it := range items {\n     4\t\t\tsum += it.Price\n     5\t\t}",
			},
		},
		{
			name:     "already made",
			file:     fn,
			edits:    []Replace{{"sum += it.Cost", "sum += it.Price // in cents"}, {"\t\tsum += it.Cost", "\t\tsum += it.Price"}},
			problems: []string{"edit 1 of 2: old_text not found in", "No edit was made."},
		},
		{
			name:     "already made, one edit",
			file:     fn,
			edits:    []Replace{{"for it in items:", "for _, it := range items {"}},
			problems: []string{"new_text is already in the file, so this edit may have been made already."},
		},
		{name: "nothing like it", file: fn, edits: []Replace{{"no such line", "x"}}, problems: []string{"old_text not found in"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "f")
			os.WriteFile(path, []byte(c.file), 0o644)
			_, loose, err := edit(path, c.edits)
			got, _ := os.ReadFile(path)
			if c.problems != nil {
				if err == nil {
					t.Fatalf("no error; file %q", got)
				}
				for _, p := range c.problems {
					if !strings.Contains(err.Error(), p) {
						t.Errorf("error %q\ndoes not say %q", err, p)
					}
				}
				if string(got) != c.file {
					t.Errorf("a failed edit changed the file: %q", got)
				}
				if c.name == "nothing like it" && strings.Contains(err.Error(), "\n") {
					t.Errorf("a hint for a text unlike any line: %q", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.want || loose != c.loose {
				t.Errorf("file %q loose %v, want %q loose %v", got, loose, c.want, c.loose)
			}
		})
	}
}

// F-BOX-05 1.
func TestPrepareEdit(t *testing.T) {
	for in, want := range map[string]string{
		`{"path":"f","edits":"[{\"old_text\":\"a\",\"new_text\":\"b\"}]"}`: `{"edits":[{"old_text":"a","new_text":"b"}],"path":"f"}`,
		`{"path":"f","edits":{"old_text":"a","new_text":"b"}}`:             `{"edits":[{"new_text":"b","old_text":"a"}],"path":"f"}`,
		`{"path":"f","edits":[{"old_text":"a","new_text":"b"}]}`:           `{"path":"f","edits":[{"old_text":"a","new_text":"b"}]}`,
		`{"path":"f","edits":"not json"}`:                                  `{"path":"f","edits":"not json"}`,
		`{"path":"f"}`:                                                     `{"path":"f"}`,
		`{"path":"f","old_text":"a","new_text":""}`:                        `{"edits":[{"new_text":"","old_text":"a"}],"path":"f"}`,
		`{"path":"f","old_text":"a"}`:                                      `{"path":"f","old_text":"a"}`,
		`{"path":"f","old_text":"a","new_text":"b","edits":[]}`:            `{"path":"f","old_text":"a","new_text":"b","edits":[]}`,
		`nonsense`: `nonsense`,
	} {
		if got := prepareEdit(in); got != want {
			t.Errorf("prepareEdit(%s)\n= %s\nwant %s", in, got, want)
		}
	}
}

// An edit that cannot write the file fails, and leaves it as it was.
// F-BOX-05 E8.
func TestEditReadOnly(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only file")
	}
	path := filepath.Join(t.TempDir(), "f")
	os.WriteFile(path, []byte("a\n"), 0o444)
	if _, _, err := edit(path, []Replace{{"a", "b"}}); err == nil {
		t.Fatal("wrote a read-only file")
	}
	if got, _ := os.ReadFile(path); string(got) != "a\n" {
		t.Fatalf("file %q", got)
	}
}
