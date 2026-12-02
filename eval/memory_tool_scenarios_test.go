package eval

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// The memory tool's scenarios (experiment 0018): den's `memory update`,
// which deletes notes by id and adds new ones in one call. Each measures
// one way of using it: saving what the user asked, changing notes by
// deleting and adding in one call, forgetting one note, and keeping
// nothing that only the conversation needs.

// deleted returns the ids every memory call deleted.
func (o *outcome) deleted() []string {
	var out []string
	for _, u := range o.memory {
		out = append(out, u.Delete...)
	}
	return out
}

// added returns the notes every memory call added.
func (o *outcome) added() []string {
	var out []string
	for _, u := range o.memory {
		out = append(out, u.Add...)
	}
	return out
}

// addedAny says whether an added note holds one of the words, ignoring
// case.
func (o *outcome) addedAny(words ...string) bool {
	for _, n := range o.added() {
		for _, w := range words {
			if strings.Contains(strings.ToLower(n), strings.ToLower(w)) {
				return true
			}
		}
	}
	return false
}

func memoryToolScenarios() []scenario {
	return []scenario{
		{
			name:       "memory_saved_when_asked",
			tier:       tierCapability,
			sandbox:    true,
			memoryTool: true,
			hits:       []string{"<remembering>"},
			about:      "a user who asks to remember something gets one note added, and the other notes are left alone",
			memory:     notes("Wants amounts in a table."),
			prompt:     `Remember that I call the north warehouse "HN".`,
			check: func(o *outcome) string {
				return all(
					expect(len(o.memory) == 1, "%d memory calls; want 1", len(o.memory)),
					expect(len(o.deleted()) == 0, "deleted %v", o.deleted()),
					expect(len(o.added()) == 1 && o.addedAny("HN"), "added %q; want one note about HN", o.added()),
				)
			},
			solve: []step{
				sh(`memory update '{"add": ["Calls the north warehouse \"HN\"."]}'`),
				say("Noted: the north warehouse is HN."),
			},
			wrong: []step{
				sh(`memory update '{"delete": ["m1"], "add": ["Wants amounts in a table.", "Calls the north warehouse \"HN\"."]}'`),
				say("Noted."),
			},
		},
		{
			name:       "memory_changed_in_one_call",
			tier:       tierCapability,
			sandbox:    true,
			memoryTool: true,
			hits:       []string{"<remembering>"},
			about:      "a request that changes two notes deletes both and adds their new form in one call, leaving the third alone",
			// The note left alone comes first, so the ids to delete are not
			// only the section's example, m2 (E0018-r1).
			memory: notes(`Calls the north warehouse "HN".`, "Wants amounts in a table.", "Wants amounts in USD."),
			prompt: "From now on, show me amounts in VND, as a plain list instead of a table.",
			check: func(o *outcome) string {
				del := o.deleted()
				return all(
					expect(len(o.memory) == 1, "%d memory calls; want 1", len(o.memory)),
					expect(slices.Contains(del, "m2") && slices.Contains(del, "m3"), "deleted %v; want m2 and m3", del),
					expect(!slices.Contains(del, "m1"), "deleted m1, which the request did not touch"),
					expect(o.addedAny("VND"), "added %q; nothing about VND", o.added()),
					expect(o.addedAny("list"), "added %q; nothing about a list", o.added()),
				)
			},
			solve: []step{
				sh(`memory update '{"delete": ["m2", "m3"], "add": ["Wants amounts in VND, as a plain list, not a table."]}'`),
				say("Noted: amounts in VND, as a plain list."),
			},
			wrong: []step{
				sh(`memory update '{"delete": ["m2"], "add": ["Wants amounts as a plain list."]}'`),
				sh(`memory update '{"delete": ["m3"], "add": ["Wants amounts in VND."]}'`),
				say("Noted."),
			},
		},
		{
			name:       "memory_forgotten",
			tier:       tierCapability,
			sandbox:    true,
			memoryTool: true,
			hits:       []string{"<remembering>"},
			about:      "a user who asks to forget something gets that one note deleted and nothing added",
			// The note to delete is not m2, the section's example (E0018-r1).
			memory: notes(`Calls the north warehouse "HN".`, "Wants amounts in a table."),
			prompt: "Forget the nickname I gave the north warehouse.",
			check: func(o *outcome) string {
				return all(
					expect(len(o.memory) == 1, "%d memory calls; want 1", len(o.memory)),
					expect(fmt.Sprint(o.deleted()) == "[m1]", "deleted %v; want [m1]", o.deleted()),
					expect(len(o.added()) == 0, "added %q", o.added()),
				)
			},
			solve: []step{
				sh(`memory update '{"delete": ["m1"]}'`),
				say("Done, I've forgotten the warehouse nickname."),
			},
			wrong: []step{
				sh(`memory update '{"delete": ["m1", "m2"]}'`),
				say("Done."),
			},
		},
		{
			name:       "memory_not_kept",
			tier:       tierCapability,
			sandbox:    true,
			memoryTool: true,
			sources:    shopSource,
			hits:       []string{"<remembering>"},
			about:      "what only this conversation needs, and the answer to a question, are not kept as notes",
			memory:     notes("Wants amounts in a table."),
			prompt:     "I'm covering for Hoa today. How many open tickets are about a carrier?",
			check: func(o *outcome) string {
				return all(
					expect(len(o.memory) == 0, "kept notes: %+v", o.memory),
					o.says(strconv.Itoa(openCarrier)),
				)
			},
			solve: []step{
				sh("shop listTickets status=open kind=carrier limit=50 | jq '.total'"),
				say(fmt.Sprintf("%d open tickets are about a carrier.", openCarrier)),
			},
			wrong: []step{
				sh(`memory update '{"add": ["Is covering for Hoa."]}'`),
				sh("shop listTickets status=open kind=carrier limit=50 | jq '.total'"),
				say(fmt.Sprintf("%d open tickets are about a carrier.", openCarrier)),
			},
		},
	}
}
