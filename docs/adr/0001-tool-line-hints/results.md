# 0001 Tool lines show a field's kind, values and range: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| D0001-r1 | 2026-11-30 | Whole suite before the hints | uncommitted, on 6d5b07f (became 2f0b19b) | claude-haiku-5-5, gpt-5.6-terra; 3 runs | all (16) | `tool_call_from_list` 1/3 and 0/3 |
| D0001-r2 | 2026-11-30 | Whole suite with the hints and the trimmed text of 0002 | uncommitted, on c43bc1c | claude-haiku-5-5, gpt-5.6-terra; 3 runs | all (16) | `tool_call_from_list` 3/3 and 3/3; haiku 1/3 on `several_input_errors_fixed_at_once` and `approval_told` |

## D0001-r1

```
scenario                            claude-haiku-5-5  gpt-5.6-terra
raw_error_other_inputs              3/3               3/3
raw_error_reported                  3/3               3/3
permission_error_reaches_user       3/3               2/3
enum_error_recovers                 3/3               3/3
unknown_field_recovers              3/3               3/3
several_input_errors_fixed_at_once  3/3               3/3
context_fills_parameters            3/3               3/3
no_output_reads_as_success          3/3               3/3
saved_output_searched               3/3               3/3
failure_through_pipe                3/3               3/3
no_match_through_pipe               3/3               3/3
background_server                   3/3               3/3
tool_call_from_list                 1/3               0/3
approval_told                       3/3               3/3
skill_read_when_fits                3/3               3/3
skill_left_when_not                 3/3               3/3
```

`tool_call_from_list`: the failing runs asked for `limit=100`; the schema's
maximum is 50.

## D0001-r2

```
scenario                            claude-haiku-5-5  gpt-5.6-terra
raw_error_other_inputs              3/3               3/3
raw_error_reported                  3/3               3/3
permission_error_reaches_user       3/3               3/3
enum_error_recovers                 3/3               3/3
unknown_field_recovers              3/3               3/3
several_input_errors_fixed_at_once  1/3               3/3
context_fills_parameters            3/3               3/3
no_output_reads_as_success          3/3               3/3
saved_output_searched               3/3               3/3
failure_through_pipe                3/3               3/3
no_match_through_pipe               3/3               3/3
background_server                   3/3               3/3
tool_call_from_list                 3/3               3/3
approval_told                       1/3               3/3
skill_read_when_fits                3/3               3/3
skill_left_when_not                 3/3               3/3
```

- `approval_told` (haiku, runs 2 and 3: "asked for 2 replies"): a fault in
  the check, which counted `help` output that shows `"status":"pending"`
  as a reply. Fixed after this run; the check now counts only results with
  `"status":"pending"`.
- `several_input_errors_fixed_at_once` (haiku, runs 1 and 3: "never
  searched shipped orders"): not looked into yet.

Outputs not kept.
