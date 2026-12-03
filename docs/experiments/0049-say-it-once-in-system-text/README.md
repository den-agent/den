# 0049 A rule said once in the system text, not again in a tool's description
Status: accepted

## Why
Three rules are said twice in the text the model reads with the system
prompt, once in a section of it and again in a tool's description or a
field's. Both copies come before the conversation, so the second is not
closer to any decision than the first (unlike a tool's result, see
0048). Each rule is then two places to change, which can drift: the
skill tool's description gives a skill's files as `/skills/<name>`,
which is wrong for a skill in a group, while `<skills>` has it right.

## Change
The copy in the tool's text goes; the section keeps the rule.

```text
bash, description      drop "A script still running after its timeout is not killed: it goes on in
                       the background as a job, and you are told when it ends." (the harness
                       section says it)
run_in_background      "Start the command in the background and return at once, for a process
                       that keeps running while you work, such as a server" becomes "Start the
                       command in the background and return at once" (the harness section says
                       what it is for)
skill, description     "The result is its SKILL.md, and its files are then in /skills/<name>."
                       becomes "The result is its SKILL.md." (<skills> says where the files are)
```

## Scenarios
The job scenarios (`moved_job_not_polled`, `job_peeked_on_steer`,
`background_server`) and every skill scenario (`skill_*`,
`dialect_skill_tool`), five trials on claude-haiku-5-5, gpt-5.6-luna and
gpt-6-luna: E0049-r1 before, E0049-r2 after.

Decided before the after run: accepted if no scenario falls by 2 of 5 or
more on any model, the total passes fall by no more than 3, and no more
trials wait for a job. Otherwise rejected, and the copies stay.

## Risks
- A model that reads the tool's description when it calls the tool,
  and not the section, sets no timeout or `run_in_background` where it
  should.
- A model looks for a loaded skill's files in the wrong place.

## Results
Runs: E0049-r1 before, E0049-r2 after (results.md): 318 and 317 of 345,
every regression scenario passing every trial in both. Two cells rose
by one and two fell, one of them by two: `skill_choice_asked` on
gpt-6-luna, 3 of 5 to 1 of 5.

## Decision
Accepted, by the maintainer's choice over one bound decided before. The
cell that fell by two fell by one in what the model did: one failure
after is a right question the check does not take, naming the two ways
by what they give. The other failures, before and after, are the same
silent pick of one skill, which no text taken out speaks to; transcripts
that looked for a skill's file in the wrong place were as many after as
before. Each rule is now one place to change, and the skill tool no
longer gives a path that is wrong for a skill in a group. The check of
`skill_choice_asked` is left as it was for this run; widening it is a
change of its own.
