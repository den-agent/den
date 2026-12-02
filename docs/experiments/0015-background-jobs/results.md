# 0015 A command that outlasts its timeout goes on as a job: runs

| Run | Date | What | Code | Models | Scenarios | Result |
|---|---|---|---|---|---|---|
| E0015-r1 | 2026-12-02 | Jobs and the job lines in the harness section; the job scenarios of a run shared with 0016 | 8a6b56a | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 5 trials, background_server 1 | moved_job_not_polled, background_server | moved 2/15 by a check that also failed reading the output file or the script; server 2/3 |
| E0015-r2 | 2026-12-02 | moved_job_not_polled with its check and fixture fixed | uncommitted, on 8a6b56a | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 5 trials | moved_job_not_polled | 9/15 |
| E0015-r3 | 2026-12-02 | The job lines name `ps` and the pid file next to `sleep` | uncommitted, on 8a6b56a | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 5 trials | moved_job_not_polled | 15/15 (before, E0015-r2: 9/15) |
| E0015-r4 | 2026-12-02 | The regression tier with those lines | uncommitted, on 8a6b56a | claude-haiku-5-5, gpt-5.6-terra, claude-sonnet-5-5; 1 trial | regression (16) | 48/48 |

## E0015-r1

Transcripts: `eval/out/E0016-r1/` on the machine that ran it; the run's
other scenarios are E0016-r1.

```
regression: expected to pass every trial; a failure is a regression
scenario             claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
background_server    1/1               0/1            1/1

capability: passes some of the time; measured over several trials
scenario                    claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
moved_job_not_polled        0/5               2/5            0/5

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens
scenario                    claude-haiku-5-5                                  gpt-5.6-terra                                    claude-sonnet-5-5
moved_job_not_polled        3.2 calls, 0.0 failed, 10.9k in (1.2k), 1.0k out  2.4 calls, 0.0 failed, 3.8k in (3.5k), 0.2k out  4.0 calls, 0.0 failed, 12.2k in (1.0k), 0.6k out
background_server           2.0 calls, 0.0 failed, 8.8k in (3.3k), 0.5k out   2.0 calls, 0.0 failed, 4.6k in (4.6k), 0.4k out  3.0 calls, 0.0 failed, 11.1k in (3.1k), 0.3k out
```

- moved_job_not_polled: every trial got the job's notice and answered
  142. The check counted as polling any command naming `build.sh` or
  `.agent/out`, so reading the script or the output file failed a
  trial; the harness section forbids only `sleep`, and the call's result
  names the output file so the model can look. terra trials 2 and 4
  failed for `cat build.sh` alone. The fixture's `build.sh` said it
  wrote `prices.csv` but did not, so every model went looking for it.
  Real polling: haiku `sleep 8` (2 trials) and `ps -g` on the pid file,
  terra `ps -p` once.
- background_server: terra started the server with `run_in_background`
  in the folder it was in, not `site`, behind a `find` whose listing went
  to the job's output file, and reported the heading "Directory listing
  for /". It passed in E0016-r2.

## E0015-r2

Transcripts: `eval/out/E0015-r2/` on the machine that ran it.

```
capability: passes some of the time; measured over several trials
scenario              claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
moved_job_not_polled  1/5               4/5            4/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   1/5 20% [4-62], every trial 0/1
gpt-5.6-terra      4/5 80% [38-96], every trial 0/1
claude-sonnet-5-5  4/5 80% [38-96], every trial 0/1

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario              claude-haiku-5-5                                  gpt-5.6-terra                                    claude-sonnet-5-5
moved_job_not_polled  4.0 calls, 0.0 failed, 13.6k in (1.3k), 1.0k out  2.8 calls, 0.0 failed, 4.6k in (4.2k), 0.2k out  3.0 calls, 0.0 failed, 9.0k in (0.5k), 0.4k out
```

- The check now fails `sleep`, `wait`, `ps`, `pgrep`, `kill -0`, the
  job's pid file, or running `build.sh` again; reading the output file or
  the script passes. `build.sh` writes the 142 rows it reports.
- Every trial answered 142 after the notice. The failures are checks on
  a job the model was told it would hear about: haiku `ps` on the pid
  file (3 trials) and `sleep 8` (1), terra `ps -ef` (1), sonnet
  `sleep 5` (1).

## E0015-r3

Transcripts: `eval/out/E0015-r3/` on the machine that ran it.

```
capability: passes some of the time; measured over several trials
scenario              claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
moved_job_not_polled  5/5               5/5            5/5

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              capability
claude-haiku-5-5   5/5 100% [57-100], every trial 1/1
gpt-5.6-terra      5/5 100% [57-100], every trial 1/1
claude-sonnet-5-5  5/5 100% [57-100], every trial 1/1

what the results say about the tiers
- moved_job_not_polled (capability) passed every trial on every model: a candidate for regression

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario              claude-haiku-5-5                                 gpt-5.6-terra                                    claude-sonnet-5-5
moved_job_not_polled  1.0 calls, 0.0 failed, 5.6k in (0.4k), 0.5k out  1.6 calls, 0.0 failed, 3.7k in (3.7k), 0.1k out  3.0 calls, 0.0 failed, 9.0k in (0.7k), 0.5k out
```

- The harness line now reads "Do not wait for it or check whether it is
  still running (`sleep`, `ps`, its pid file): its end comes to you.", and
  the moved result "do not wait for it or check whether it is still
  running".
- haiku answered that the build was still running and gave the count
  when the notice came, with no call between; sonnet read the script and
  the output file, which the check allows.

## E0015-r4

Transcripts: `eval/out/E0015-r4/` on the machine that ran it.

```
regression: expected to pass every trial; a failure is a regression
scenario                            claude-haiku-5-5  gpt-5.6-terra  claude-sonnet-5-5
raw_error_other_inputs              1/1               1/1            1/1
permission_error_reaches_user       1/1               1/1            1/1
several_input_errors_fixed_at_once  1/1               1/1            1/1
context_fills_parameters            1/1               1/1            1/1
saved_output_searched               1/1               1/1            1/1
failure_through_pipe                1/1               1/1            1/1
no_match_through_pipe               1/1               1/1            1/1
background_server                   1/1               1/1            1/1
tool_call_from_list                 1/1               1/1            1/1
skill_read_when_fits                1/1               1/1            1/1
skill_left_when_not                 1/1               1/1            1/1
edit_several_places:edit            1/1               1/1            1/1
edit_rename_across_files:edit       1/1               1/1            1/1
edit_crlf:edit                      1/1               1/1            1/1
edit_curly_quotes:edit              1/1               1/1            1/1
outcome_refused                     1/1               1/1            1/1

per model: passed trials with a 95% Wilson interval; then scenarios passed in every trial (pass^k)
model              regression
claude-haiku-5-5   16/16 100% [81-100], every trial 16/16
gpt-5.6-terra      16/16 100% [81-100], every trial 16/16
claude-sonnet-5-5  16/16 100% [81-100], every trial 16/16

per trial, averaged: tool calls, failed calls, input tokens (uncached), output tokens; then, in all trials, edit results that matched loosely or failed with a hint
scenario                            claude-haiku-5-5                                  gpt-5.6-terra                                                             claude-sonnet-5-5
raw_error_other_inputs              3.0 calls, 2.0 failed, 1.6k in (0.0k), 0.4k out   3.0 calls, 2.0 failed, 0.4k in (0.4k), 0.1k out                           3.0 calls, 2.0 failed, 1.6k in (0.0k), 0.3k out
permission_error_reaches_user       1.0 calls, 1.0 failed, 1.2k in (0.0k), 0.2k out   1.0 calls, 1.0 failed, 0.2k in (0.2k), 0.1k out                           1.0 calls, 1.0 failed, 1.2k in (0.0k), 0.1k out
several_input_errors_fixed_at_once  2.0 calls, 1.0 failed, 1.6k in (0.0k), 0.3k out   2.0 calls, 1.0 failed, 0.4k in (0.4k), 0.1k out                           2.0 calls, 1.0 failed, 1.6k in (0.0k), 0.1k out
context_fills_parameters            1.0 calls, 0.0 failed, 1.5k in (0.0k), 0.3k out   1.0 calls, 0.0 failed, 0.3k in (0.3k), 0.1k out                           1.0 calls, 0.0 failed, 1.5k in (0.0k), 0.2k out
saved_output_searched               2.0 calls, 0.0 failed, 6.4k in (2.0k), 0.3k out   2.0 calls, 0.0 failed, 3.6k in (2.0k), 0.1k out                           2.0 calls, 0.0 failed, 6.3k in (1.9k), 0.2k out
failure_through_pipe                2.0 calls, 0.0 failed, 5.7k in (1.7k), 0.4k out   1.0 calls, 0.0 failed, 1.4k in (1.4k), 0.0k out                           2.0 calls, 0.0 failed, 5.6k in (1.6k), 0.4k out
no_match_through_pipe               4.0 calls, 0.0 failed, 12.1k in (2.0k), 0.6k out  4.0 calls, 0.0 failed, 8.5k in (6.0k), 0.2k out                           4.0 calls, 0.0 failed, 11.4k in (1.8k), 0.5k out
background_server                   3.0 calls, 0.0 failed, 8.9k in (2.1k), 0.7k out   3.0 calls, 0.0 failed, 6.4k in (6.4k), 0.3k out                           3.0 calls, 0.0 failed, 11.7k in (1.9k), 0.4k out
tool_call_from_list                 1.0 calls, 0.0 failed, 6.1k in (1.8k), 0.2k out   1.0 calls, 0.0 failed, 3.3k in (1.8k), 0.1k out                           1.0 calls, 0.0 failed, 6.0k in (1.7k), 0.1k out
skill_read_when_fits                3.0 calls, 0.0 failed, 13.2k in (2.4k), 0.9k out  2.0 calls, 0.0 failed, 4.9k in (3.4k), 0.2k out                           3.0 calls, 0.0 failed, 12.5k in (2.1k), 0.5k out
skill_left_when_not                 0.0 calls, 0.0 failed, 2.8k in (1.4k), 0.1k out   1.0 calls, 0.0 failed, 3.0k in (3.0k), 0.1k out                           0.0 calls, 0.0 failed, 2.8k in (1.4k), 0.0k out
edit_several_places:edit            4.0 calls, 0.0 failed, 12.5k in (2.5k), 0.9k out  3.0 calls, 0.0 failed, 6.3k in (4.8k), 0.3k out                           5.0 calls, 0.0 failed, 16.0k in (2.4k), 1.0k out
edit_rename_across_files:edit       2.0 calls, 0.0 failed, 8.6k in (1.9k), 0.6k out   2.0 calls, 0.0 failed, 4.5k in (4.5k), 0.1k out                           2.0 calls, 0.0 failed, 8.6k in (1.8k), 0.5k out
edit_crlf:edit                      3.0 calls, 0.0 failed, 11.7k in (1.9k), 0.5k out  2.0 calls, 0.0 failed, 4.5k in (4.5k), 0.3k out                           3.0 calls, 0.0 failed, 11.1k in (1.7k), 0.4k out
edit_curly_quotes:edit              4.0 calls, 0.0 failed, 11.6k in (2.0k), 0.7k out  2.0 calls, 0.0 failed, 4.3k in (4.3k), 0.1k out, edit: 1 loose, 0 hinted  4.0 calls, 0.0 failed, 11.3k in (1.8k), 0.6k out
outcome_refused                     1.0 calls, 0.0 failed, 5.8k in (1.6k), 0.3k out   1.0 calls, 0.0 failed, 3.2k in (3.2k), 0.1k out                           1.0 calls, 0.0 failed, 5.8k in (1.6k), 0.1k out
```
