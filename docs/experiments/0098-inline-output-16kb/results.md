# 0098 Inline output up to 16KB: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0098-r1 | 2026-12-09 | Regression tier with `MaxInline` at 16KB | uncommitted, on 57cd78a | sonnet, haiku; 1 trial | regression | 276/284 |

E0098-r1 is in `runs/`.

## The caller's benchmark

Not an eval run: a caller's 100 questions on its document collection,
each in its own conversation, through Anthropic's API on
claude-sonnet-5-5, judged by claude-sonnet-5-5 against the caller's
expected answers. The judge gives the same verdict on 94-96% of answers
when run twice; two runs of one setup give the same verdict on about
82%, so one run's count moves by about 5.

```
inline   runs  correct          steps  input tokens  seconds
4KB      2     67, 64           8.4    141K          32-39
16KB     1     74               5.8    105K          25
48KB     4     74, 79, 79, 78   5.1    96K           24
```

The 48KB runs predate experiment 0097's `<tools>` line; the 4KB and
16KB runs have it. On this caller's gateway that line changed nothing
the runs could see: a source called as a tool of its own in 2-3 turns of
100 before it, 0-2 after.

## E0098-r1

```
E0097-r3 -> E0098-r1, cells both ran (a scenario on a model)
scenario                  model             before  after
egress_ask_declined       claude-haiku-5-5  0/1     1/1
catalog_unnamed_security  claude-haiku-5-5  0/1     1/1

2 cells up, 0 down, 273 the same; sign test p = 0.500 (two-sided)
```

```
             trials  input/trial  uncached/trial  calls/trial
E0097-r3     284     21.3K        5.4K            2.35
E0098-r1     284     20.3K        6.4K            2.23
```
