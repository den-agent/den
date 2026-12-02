package client

import (
	"slices"
	"strings"
	"unicode"
)

// ParseSlash splits what a user typed into the skills it chooses and the
// rest, for agent.Message.Skills and Content: each word at the start that
// is "/" and the name of one of skills, such as the turn's, is a choice.
// The first word that is not ends them, and stays in the text, so a path
// such as "/workspace/a.csv" or a date such as "3/12" is never one. A
// caller with commands of its own, such as one that starts a new
// conversation, handles those before.
func ParseSlash(text string, skills []string) (chosen []string, rest string) {
	rest = strings.TrimLeftFunc(text, unicode.IsSpace)
	for strings.HasPrefix(rest, "/") {
		end := strings.IndexFunc(rest, unicode.IsSpace)
		if end < 0 {
			end = len(rest)
		}
		name := rest[1:end]
		if !slices.Contains(skills, name) {
			break
		}
		if !slices.Contains(chosen, name) {
			chosen = append(chosen, name)
		}
		rest = strings.TrimLeftFunc(rest[end:], unicode.IsSpace)
	}
	if chosen == nil {
		return nil, text
	}
	return chosen, rest
}
