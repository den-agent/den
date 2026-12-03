---
name: report
description: Builds the weekly sales report.
allowed-tools: Bash(python3:*)
metadata:
  when: Use when asked for the weekly sales report.
---
# Report

Run `python3 ${CLAUDE_SKILL_DIR}/scripts/report.py`, and keep a checklist with `TodoWrite`.
For a chart, run `npx --yes @acme/charts@2 render`.
