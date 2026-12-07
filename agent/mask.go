package agent

import (
	"cmp"
	"slices"
	"strings"
)

// maskRun is the length of the shortest piece of a secret the masker hides:
// a value shorter than this is hidden only whole. A piece this long that
// also occurs in other text is hidden there too, which is rare at this
// length and costs only a mark.
const maskRun = 12

// Masker hides secret values in text the model reads. It hides every run
// of at least min(maskRun, len(value)) bytes that occurs in a value, so a
// value cut in two (at the edge of an excerpt, or printed in parts) is
// hidden as well as a whole one. A value the model's code changes (reversed,
// encoded) is not found.
type Masker struct {
	secrets []maskSecret
}

type maskSecret struct {
	name, value string
	run         int
	grams       map[string]struct{} // every substring of value of length run
}

// NewMasker returns a Masker for values by name. Empty values are left
// out. It returns nil when there is nothing to hide, and a nil Masker hides
// nothing.
func NewMasker(values map[string]string) *Masker {
	var m Masker
	for name, v := range values {
		if v == "" {
			continue
		}
		s := maskSecret{name: name, value: v, run: min(maskRun, len(v)), grams: map[string]struct{}{}}
		for i := 0; i+s.run <= len(v); i++ {
			s.grams[v[i:i+s.run]] = struct{}{}
		}
		m.secrets = append(m.secrets, s)
	}
	if len(m.secrets) == 0 {
		return nil
	}
	// The longest value first, so that where two overlap the longer one
	// names the run.
	slices.SortFunc(m.secrets, func(a, b maskSecret) int {
		return cmp.Or(cmp.Compare(len(b.value), len(a.value)), strings.Compare(a.name, b.name))
	})
	return &m
}

// Mask returns s with each hidden run replaced by msgHidden of its
// secret's name, and how many runs it replaced.
func (m *Masker) Mask(s string) (masked string, hidden int) {
	if m == nil || s == "" {
		return s, 0
	}
	owner := make([]int, len(s)) // 1 + the index of the secret that hides the byte, or 0
	found := false
	for k, sec := range m.secrets {
		for i := 0; i+sec.run <= len(s); {
			if owner[i] != 0 {
				i++
				continue
			}
			if _, ok := sec.grams[s[i:i+sec.run]]; !ok {
				i++
				continue
			}
			j := i + sec.run
			for j < len(s) && owner[j] == 0 && strings.Contains(sec.value, s[i:j+1]) {
				j++
			}
			for p := i; p < j; p++ {
				owner[p] = k + 1
			}
			found = true
			i = j
		}
	}
	if !found {
		return s, 0
	}
	var b strings.Builder
	n := 0
	for i := 0; i < len(s); {
		if owner[i] == 0 {
			j := i
			for j < len(s) && owner[j] == 0 {
				j++
			}
			b.WriteString(s[i:j])
			i = j
			continue
		}
		k := owner[i]
		for i < len(s) && owner[i] == k {
			i++
		}
		b.WriteString(msgHidden(m.secrets[k-1].name))
		n++
	}
	return b.String(), n
}

// maskMessage hides secrets in what the model reads of msg: its text, its
// context, its memory notes, its tool calls' input and a compaction's
// summary. Slices it changes are copied first, so a message shared with
// the caller's history is not written into. It returns how many runs it
// hid.
func (m *Masker) maskMessage(msg *Message) int {
	if m == nil {
		return 0
	}
	n := 0
	text := func(s *string) {
		var k int
		*s, k = m.Mask(*s)
		n += k
	}
	text(&msg.Content)
	text(&msg.Reasoning)
	text(&msg.Context)
	if len(msg.ToolCalls) > 0 {
		msg.ToolCalls = slices.Clone(msg.ToolCalls)
		for i := range msg.ToolCalls {
			text(&msg.ToolCalls[i].Input)
		}
	}
	if len(msg.Memory) > 0 {
		msg.Memory = slices.Clone(msg.Memory)
		for i := range msg.Memory {
			text(&msg.Memory[i].Text)
		}
	}
	if c := msg.Compaction; c != nil {
		cc := *c
		text(&cc.Summary)
		cc.Running = slices.Clone(cc.Running)
		for i := range cc.Running {
			text(&cc.Running[i])
		}
		msg.Compaction = &cc
	}
	return n
}
