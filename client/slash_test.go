package client

import (
	"slices"
	"testing"
)

// R-CLIENT-06.
func TestParseSlash(t *testing.T) {
	skills := []string{"finance-report", "memo-format"}
	for _, c := range []struct {
		text, rest string
		chosen     []string
	}{
		{"/finance-report summarize this month", "summarize this month", []string{"finance-report"}},
		{"  /finance-report  /memo-format\nfor the board", "for the board", []string{"finance-report", "memo-format"}},
		{"/finance-report", "", []string{"finance-report"}},
		{"/finance-report /finance-report go", "go", []string{"finance-report"}},
		{"/finance-report /workspace/a.csv", "/workspace/a.csv", []string{"finance-report"}},
		{"/workspace/a.csv is wrong", "/workspace/a.csv is wrong", nil},
		{"/other go", "/other go", nil},
		{"due 3/12 /finance-report", "due 3/12 /finance-report", nil},
	} {
		chosen, rest := ParseSlash(c.text, skills)
		if !slices.Equal(chosen, c.chosen) || rest != c.rest {
			t.Errorf("%q: %q %q, want %q %q", c.text, chosen, rest, c.chosen, c.rest)
		}
	}
}
