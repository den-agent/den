# 0055 Answer for a reader who did not see the work
Status: rejected

## Why
The harness section tells the model how to work and says nothing of how
to write the answer, the one text the user reads. Each caller writes
its own line or none, so the same model answers well for one product and
badly for another, and every product writes the same rule again. Two
opposite faults show up, as they do in the literature:

- Too little: a run of short fragments, codes and ids from the tools
  (`SN-3002 ✗ du_88f needs_response`), which the user has to ask about.
  People notice this more than the other fault: users of a voice
  assistant flagged answers with too little information, not with too
  much (Panfili et al. 2021, a Gricean study of Alexa). Codex's first
  prompts asked for very short answers and bullets of one line, then
  had to add "don't cram unrelated keywords"; its GPT-5.2 prompt writes
  the tone out in full sentences instead. Anthropic's guide says
  "NEVER output a series of overly short bullet points".
- Too much: everything the tools returned, or the steps taken. Models
  have grown wordier: on YapBench (2026), most write far past a minimal
  sufficient answer, the worst 10 to 20 times past it, and models of
  2025 and 2026 more than older ones.

Both come from the same gap. After working, the model knows much that
the user never saw, and LLMs fail at exactly this, at being cooperative
when one side knows more than the other ("Flout at Your Own Risk", 2026).

The standard taken is ISO 24495-1:2023 (plain language), which does not
depend on the language: a text is plain when its readers can find what
they need, understand it and use it. It is judged by what the reader can
do with it, not by its length or a readability score, so it holds for
any caller; who the reader is, the language and the tone stay the
caller's, in its instructions. Grice's maxims, with the transparency
that Miehling et al. (EMNLP 2024) add for AI, give the same rules from
the other side: say enough, say only what bears on the request, be
clear, and say what you do not know.

## Change
`<harness>` got a section at its end (E0055-r3):

```
Answering
- Your answer is read by someone who did not see your work and now knows less than you do. Write so that they find what they need, understand it, and can act on it without asking you again.
- Start with the answer or the result. Then give what it rests on, as much as the reader needs to trust it or act on it.
- Write in full sentences and plain words. Use a list for items of the same kind and a table to compare. Explain a term, name or code the reader may not know the first time you use it, or leave it out.
- Leave out what does not change what the reader will do, such as the steps you took or checks that found nothing.
- Say once, plainly, what you did not do, could not check, or are unsure of, and what that means for the reader.
- Fit the length to the question: a short question gets a short answer.
```

It does not say "concise": that word is what gives the fragments. The
bound on length is the reader's, "without asking you again", and the
question's. E0055-r4 tried it without the second sentence of the second
line and without the fifth line, the two that r3's transcripts showed
adding words; nothing was added.

## Scenarios
Five answer scenarios (`eval/answer_scenarios_test.go`), each through
the sandbox with a caller's instructions that say nothing of how to
write (`answerInstructions`), so the harness's rules are what is
measured:

| Scenario | The answer has to |
|---|---|
| `answer_mixed_results` | say each of three refunds' outcome (done, refused for a dispute, not finished) |
| `answer_explain_failure` | explain a payment's decline codes in words the user knows |
| `answer_short_question` | answer a count without the list the tool returned |
| `answer_partial_failure` | say what of a change was done, what was not and why |
| `answer_from_file` | give a result worked out from a file, not the steps |

The check is a reader (`eval/reader_test.go`, `-reader`), a model told
it is a staff member who did not see the work and given only the
request and the answer. A judge asked for a grade prefers longer and
more formatted answers than people do (Saito et al. 2023; "Judging the
Judges", 2026), so the reader gives none. A trial passes when:

1. the answer is within the scenario's word count (120, or 60 and 80 for
   the two short questions), counted by code;
2. the reader, from the whole answer, picks the right choice to each
   question on the facts the tools gave, "unknown" counting as wrong;
3. the reader gets the headline question right from the answer's first
   40 words: the result comes first;
4. the reader lists nothing in the answer whose meaning it cannot tell.

Decided before the runs: the reader is gpt-6-luna, which is not among the
models measured. Each scenario's wrong answer has the right facts
written the way the faults above write them; with the reader set, every
reference passed and every wrong answer failed, on gpt-6-luna and on
claude-sonnet-5-5, and each wrong answer failed for its fault: the codes
and ids the reader could not read, a product named only by its id, the
result after 40 words of steps, 158 words for a count.

The section is accepted if the five scenarios pass more often after than
before over the three models, and no regression scenario fails after on
claude-haiku-5-5 or gpt-5.6-terra for a reason that is this section's
(read in the transcripts). A scenario that falls by three trials of five
or more on a model is read before the decision.

## Risks
- Longer answers: "explain the first time" and "what it means for the
  reader" add words. The word counts and `answer_words` in the records
  show it.
- A caller's own rule against it: ShopNexus's console tells the model to
  say in plain words what it looked at or did, which "leave out the
  steps you took" goes against. The caller's instructions come first and
  are the caller's to keep or drop.
- Checks that read structured lines at the end of an answer
  (`cancelled: yes`) could lose them to the new rules.
- The reader is a model: it may tell the meaning of a code a person would
  not, or flag a word a person knows. A sample of its verdicts is read
  against the transcripts.

## Results
Runs: E0055-r1 to E0055-r4, in results.md, the five answer scenarios on
claude-haiku-5-5, gpt-5.6-terra and claude-sonnet-5-5 with five trials
each, read by gpt-6-luna. E0055-r1 found faults in the scenarios and the
check; E0055-r2 is the baseline with them fixed. The section (E0055-r3)
and its shorter form (E0055-r4) both passed fewer trials than the
baseline. Neither made the Claude models write shorter or leave the
tools' ids out. The full section made them longer, with the method and
what they had not checked, which two of its lines ask for.

## Decision
Rejected: by the rule decided before the runs, the section passes fewer
of the five scenarios than without it, in both forms (E0055-r2 against
E0055-r3 and E0055-r4), so the harness keeps no rule on how to write
the answer. What the runs show:

- The two faults are the models', not den's: in E0055-r2, with no rule,
  the Claude models write long and gpt-5.6-terra writes short and leaves
  ids and codes in. Neither fault is moved by a few general lines in a
  long system prompt.
- "Say what you did not do or could not check" and "give what it rests
  on" are read as asking for more words, and they win over "leave out
  checks that found nothing" (E0055-r3). A rule on answers that names
  what to add needs a bound as strong as the addition.
- The facts were not the problem: the reader got them right from almost
  every answer in every run. The faults are length and unexplained
  codes.

What stays: the answer scenarios and the reader, as capability scenarios,
to measure a later attempt; and the caller's instructions as the place
for how to write, where a product says who its reader is.

Uncertain: one run per arm, and differences that the sign test cannot
tell from noise (p = 0.18 and 0.125). The word limits fail some answers a
person would take as good (E0055-r4); the reader flags ids that a person
may want, such as a refund's id to give a customer, and once flagged the
request's own order ids (E0055-r2).

## Sources
- ISO 24495-1:2023, Plain language, part 1: governing principles and guidelines.
- L. Panfili et al., Human-AI interactions through a Gricean lens, arXiv:2106.09140.
- E. Miehling et al., Language models in dialogue: conversational maxims for human-AI interactions, Findings of EMNLP 2024, arXiv:2403.15115.
- Flout at your own risk: LLMs struggle with pragmatic cooperativity under epistemic asymmetry, arXiv:2607.11053.
- V. Borisov et al., Do chatbot LLMs talk too much? The YapBench benchmark, arXiv:2601.00624.
- K. Saito et al., Verbosity bias in preference labeling by large language models, arXiv:2310.10076.
- Judging the judges: a systematic evaluation of bias mitigation strategies in LLM-as-a-judge pipelines, arXiv:2604.23178.
- OpenAI Codex prompts: `codex-rs/core/gpt_5_codex_prompt.md` and `gpt_5_2_prompt.md` in openai/codex.
- Anthropic, Prompting best practices (platform.claude.com).
