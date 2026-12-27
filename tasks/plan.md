# Implementation plan — update-deps CI refactor

Source: code-smell review of `.github/workflows/update-deps.yml` and the
four scripts it runs (no spec file). Behaviour must not change: same PR
titles, branches, bodies, same target list.

## Overview

Remove the smells found in the update-deps pipeline in three
independently shippable commits: (A) cleanup + `/tmp` decoupling,
(B) shared shell helpers, (C) target listing moved out of YAML.

## Dependency graph

```
flake-update-summary.sh ──writes pkg lists──▶ flake-input-update.sh   (Task 2)
agent-source-update.sh ─┐
flake-input-update.sh  ─┴─ duplicated describe()/compare ──▶ scripts/lib.sh   (Task 3)
update-deps.yml `list` step ──▶ scripts/list-update-targets.sh        (Task 4)
                         └── consumes script names + matrix shape from all three bump scripts
```

Task 2 and Task 3 both edit `flake-input-update.sh`, so they run in order.
Task 4 is independent of 2–3 but goes last: it is the only change that is
fully verifiable on GitHub alone.

## Architecture decisions

- **Golden output is the test suite.** The bump scripts print to stdout
  when `$GITHUB_OUTPUT` is unset. Baseline and re-run are done back to back
  in throwaway worktrees so upstream revs match; diffs must be empty.
- **Required arg, not optional.** `flake-update-summary.sh` gets a required
  3rd arg (work dir). It has exactly one caller.
- **`lib.sh` is sourced, not executed.** It holds only `describe_rev` and
  `compare_commits`; no output-protocol helper (rejected: it hides the
  `body<<EOF` heredoc and saves ~4 lines).
- **Skipped smells:** output-protocol duplication (#6) and full-history
  checkout in every job (#9) — fixing them adds more than it removes.

## Task list

See `tasks/todo.md`.

- Phase A: Task 1 (baseline), Task 2 (cleanup + decoupling) → Checkpoint A
- Phase B: Task 3 (`lib.sh`) → Checkpoint B
- Phase C: Task 4 (`list-update-targets.sh`) → Checkpoint C

## Risks and mitigations

| Risk | Impact | Mitigation |
|---|---|---|
| A chosen target is already current, so the script prints nothing and the diff proves nothing | Med | If a baseline is empty, pick another target from the same kind until one is non-empty |
| Upstream moves between baseline and re-run | Low | Run both back to back; on a mismatch, re-take the baseline |
| `workflow_dispatch` on the refactor branch opens real PRs against that branch | High | Do not dispatch on the branch. Verify Task 4 locally by diffing JSON; confirm on `main` with a manual dispatch after merge |
| `source` path breaks when a script runs from another cwd | Low | Source via `"$(dirname "$0")/lib.sh"` |

## Open questions

- One PR per phase (3 PRs), or one PR with three commits? Default: 3 PRs,
  matching the repo's one-change-per-PR history.
