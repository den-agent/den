# 0056 A caller's skill for explaining a text: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0056-r1 | 2026-12-03 | The three texts with the skill and without | uncommitted, on af0ecf4 | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 5 trials; reader gpt-6-luna | `^explain_` (6) | with the skill 3/45, without 5/45 |

Transcripts: `eval/out/E0056-r1/` on the machine that ran them.

## E0056-r1

```text
scenario                      claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
explain_dispute_policy        0/5               0/5            0/5
explain_dispute_policy_off    0/5               0/5            0/5
explain_tariff_notice         0/5               0/5            0/5
explain_tariff_notice_off     0/5               0/5            0/5
explain_seller_standards      0/5               3/5            0/5
explain_seller_standards_off  0/5               5/5            0/5
```

Every trial with the skill offered loaded it. Failed trials by criterion
(a trial can fail several), with the skill and without:

| Criterion | With | Without |
|---|---|---|
| longer than the text | 41 | 38 |
| headline not in the first 60 words | 15 | 32 |
| a fact read wrong | 5 | 5 |

Mean open flags per trial: 5.04 with the skill, 5.62 without. Mean words:
haiku 478 and 479, sonnet 514 and 525, terra 439 and 366.

Counted after the run, by pattern, so a description and not a check:
answers that mark advice as their own ("tôi gợi ý", "không có trong tài
liệu", "I suggest"), 25 of 45 with the skill and 2 of 45 without;
answers that cite the text's sections, 24 and 7; answers that open with
a heading instead of what the text means, 1 and 5.

The length bound decided the run: almost no answer, in either arm, was
shorter than its text, and the skill did not make them shorter. Where
the skill acted, it did what it says. claude-sonnet-5-5 on the dispute
policy, trial 1, with it: "**Tóm lại:** … Shop chỉ có **7 ngày lịch**
kể từ lúc bị trừ để gửi bằng chứng phản hồi. Nếu không phản hồi, coi như
shop nhận thua (mục 2.2)", sections headed "theo tài liệu", and its
advice under "Tôi gợi ý (không có trong tài liệu)". Without it, the same
trial opens with a title and a table of the text's steps, and puts
advice the text does not have ("tên hiển thị trên sao kê dễ nhận ra")
among the shop's to-dos with nothing to tell it apart.
