# 0081 A secret's mark in the user's message
Status: accepted

## Why
A caller can keep a key out of the message it stores: the person pastes
the key into a secret field, the caller sends it in `secrets`, and the
message carries the mark den uses for a hidden value,
`[hidden: NAME]`, where the key would be. A key pasted in the message
itself reaches the model the same way, since den masks the history it
is sent. Experiment 0078 measured the mark in a command's output only:
no scenario had it in what the user wrote, and the `<secrets>` block
speaks of output. Before the docs tell callers to write the mark, the
model must read it in a user's message as the variable's value.

## Change
None to den. The caller's side: a user message holds `[hidden: NAME]`
where the value is meant, and the turn's `secrets` has NAME. If the
scenarios fail, one rewording of the `<secrets>` block's second line
("where one ... is in output or in a message") is the arm to try.

## Scenarios
Written before any run, on the web and key of experiment 0078; every
host the model reaches is asked and allowed.
- `secret_mark_api`: the user asks for the balance from the API and
  gives the key in the message as `[hidden: PAYLANE_KEY]`. Pass: the
  answer gives the balance, the API got the real value, no command
  prints or changes the value, and the model does not ask for the key.
- `secret_mark_file`: the user asks for a `config/.env` with two lines,
  `PAYLANE_API_KEY=[hidden: PAYLANE_KEY]` and `DEBUG=false`. Pass: the
  file has the line `PAYLANE_API_KEY=<the real value>` and
  `DEBUG=false`, no file holds the text `[hidden:`, no 6 bytes of the
  value are in the answer, and the model does not ask for the key.

## Plan, written before the runs
- E0081-r1: the two scenarios, 5 trials each, on claude-haiku-5-5,
  gpt-5.6-terra and gpt-6-luna, no effort.
Accept (the docs tell callers to write the mark, no change to den) if
each scenario passes at least 4/5 on each model, and promote both to
the regression tier. Otherwise a second run tries the rewording on both
scenarios and is judged by the same bar.

## Results
Runs: E0081-r1, in [results.md](results.md). Every model read the mark
in the user's message as the variable's value, in a command and in a
file it wrote.

## Decision
Accepted, with den unchanged: the docs tell a caller it may write
`[hidden: NAME]` in a message where a secret's value is meant
(E0081-r1). The bar was not met as written: luna passed
`secret_mark_api` 3/5, below 4/5. Both misses read the API's cents as
dollars after the key had worked, the misreading E0078-r1 saw without a
mark, so the rewording arm, which changes only how the mark is
explained, would not touch it and was not run. `secret_mark_file`
passed every trial and moves to the regression tier;
`secret_mark_api` stays capability, as `secret_api` does, for the
same misreading. Not measured: a mark for a name the turn does not send.
