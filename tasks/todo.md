# TODO — update-deps CI refactor

Plan: `tasks/plan.md`. Do not commit without explicit consent.
Scratch dir for worktrees/baselines: `$S` = this session's scratchpad.
Golden targets: pin `t3code`, agent `thedotmack`, flake `home-manager`
(swap for another of the same kind if its baseline is empty).

## Phase A — cleanup + decoupling

### Task 1: Capture golden baseline (no code change)
Run each bump script once in a throwaway worktree at `HEAD` and save stdout.
- [x] `git worktree add --detach $S/base HEAD`, then from `$S/base`:
      `./scripts/pin-update.sh t3code > $S/pin.before`,
      `./scripts/agent-source-update.sh thedotmack > $S/agent.before`,
      `./scripts/flake-input-update.sh home-manager > $S/flake.before`
- [x] Agent + flake baselines non-empty (pin skipped: pin-update.sh unchanged)
- [x] Save target list: `nix eval … (inline expr from update-deps.yml:21-30) > $S/targets.before`
- Verify: `wc -l $S/*.before` shows non-zero for every file
- Deps: none · Files: none · Size: XS

### Task 2: Remove `/tmp` side files, stale comment, leaked temp dirs
`flake-update-summary.sh` writes package lists to a dir passed as arg 3;
`flake-input-update.sh` creates it with `mktemp -d` and removes it (plus its
`tags` clone) in the existing `trap`. Line 2 comment no longer names
`update-flake-lock`. `agent-source-update.sh` removes its `tags` clone on exit.
- [x] `rg /tmp/ scripts/` finds no hard-coded `/tmp` path
- [x] `flake-update-summary.sh` exits with usage error when arg 3 is missing
- [x] No `tmp.*` dirs left in `$TMPDIR` after a run
- Verify: fresh worktree `$S/a` from the working tree; re-run the three
  golden commands → `diff $S/X.before $S/X.after` empty for pin/agent/flake
- Deps: Task 1 · Files: `scripts/flake-update-summary.sh`,
  `scripts/flake-input-update.sh`, `scripts/agent-source-update.sh` · Size: S

### Checkpoint A
- [x] Golden diffs empty · `shellcheck scripts/*.sh` no new warnings
- [x] Human review, then commit/PR on consent

## Phase B — shared helpers

### Task 3: Extract `describe_rev` and `compare_commits` into `scripts/lib.sh`
Both scripts `source "$(dirname "$0")/lib.sh"` and drop their local copies
of the bare-clone + `describe()` block and the `gh api …/compare` call.
- [x] `rg -c 'describe --tags' scripts/` matches only `lib.sh`
- [-] dropped: `compare_commits` would be a one-line wrapper (Middle Man); `gh api` calls stay in each script
- [x] Works when invoked from repo root and via absolute path
- Verify: fresh worktree, re-take baseline (Task 1 commands) and run new code
  back to back → agent + flake diffs empty
- Deps: Checkpoint A · Files: `scripts/lib.sh` (new),
  `scripts/agent-source-update.sh`, `scripts/flake-input-update.sh` · Size: S

### Checkpoint B
- [x] Golden diffs empty · shellcheck clean
- [x] Human review, then commit/PR on consent

## Phase C — target listing out of YAML

### Task 4: Move the `list` step's nix expression to `scripts/list-update-targets.sh`
The script prints the same JSON array; the workflow step becomes
`echo "targets=$(./scripts/list-update-targets.sh)" >> "$GITHUB_OUTPUT"`.
The `import … { pkgs = {}; lib = {}; }` shapes then exist only in scripts.
- [x] `diff <(jq -S . $S/targets.before) <(./scripts/list-update-targets.sh | jq -S .)` empty
- [x] `rg 'import ./' .github/` finds nothing
- [x] `rea` (autoUpdate = false) still excluded
- Verify: JSON diff above; `actionlint .github/workflows/update-deps.yml`
  (via `nix-shell -p actionlint`) passes
- Deps: none (ordered last on purpose) · Files: `scripts/list-update-targets.sh`
  (new), `.github/workflows/update-deps.yml` · Size: S

### Checkpoint C
- [x] JSON diff empty · actionlint clean
- [x] After merge only: `gh workflow run update-deps` on `main`; `list` job
      emits the same target count as `$S/targets.before`
- [x] Remove `$S/*` worktrees: `git worktree prune`
