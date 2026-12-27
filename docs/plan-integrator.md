# Plan: integrator, step 1 "See"

Spec: `docs/spec-integrator.md` (approved 2026-12-27). This plan covers §11
step 1 only. Steps 2 to 4 follow directly after it: see "Next steps" below.

## Primary goal

With several agents running in a repo, the user opens one page and knows within
5 seconds who is doing what, and whether any agent is waiting for them.

## Phase 0: Documentation discovery (done)

> **How this serves the primary goal:** the page is only as good as the T3 and
> Git data behind it, so both were read from the live tools, not assumed.

**Allowed APIs**, checked 2026-12-27 on the running T3 server and git 2.56.0:

- `t3 thread list --project <path-or-id> --json`: array, about 0.4 s. Used
  fields: `threadId`, `projectId`, `title`, `link` (https), `status`,
  `updatedAt`, `waitingForInput`, `blockedOnThreadWait`, `settled`,
  `parentThreadId`, `providerInstanceId`, `model`, `pullRequests`.
- `t3 thread show <id> --json --messages <n>`: object with `thread` (`branch`,
  `worktreePath`, `pendingRequestCount`, `activeRunId`, …), `messages` (`role`,
  `runId`, `text`) and `error`. About 0.5 s.
- Status values: idle, preparing, queued, starting, running, waiting,
  completed, interrupted, failed, cancelled, rolled_back.
- Unknown project: plain text and exit code 1, even with `--json`.
- `git worktree list --porcelain`: about 0.03 s.
- `git status --porcelain=v2 --branch`: 0.7 s on `/mnt/y`.

**Findings that shape the design**

- `worktreePath` is `null` for a thread working in the main checkout.
- The CLI listed 16 threads where the agent tool, with subagents included,
  listed 24. Subagent threads are therefore not visible in this step. Their
  worktrees still are, through Git, shown as "no thread found".
- A worktree path from `~/.t3/worktrees` is not a valid `--project`. Use the
  repo's main checkout.
- `go` is not on `PATH`. Run Go through `nix shell nixpkgs#go`, in a subagent.

**Patterns to copy**

- Package: `modules/home/dev/skill-browser/default.nix`.
- I/O separated from a pure `convert`, tested on `testdata`:
  `modules/home/dev/pr-dash/internal/gh/fetch.go` and `fetch_test.go`.
- Registration: `modules/home/dev.nix:37`.

**Anti-patterns**

- No reading of T3's SQLite files: private format, live server.
- No `git status` without `--no-optional-locks`: it can write to a worker's
  index.
- No invented fields. A missing field means "unknown" on the page.

## Phase 1: Readers

> **How this serves the primary goal:** they supply "who" (threads) and "what"
> (worktrees and changed files).

**Implement** in `modules/home/dev/integrator/` (`go.mod`: go 1.26.7, no
dependencies):

1. `internal/t3`: `List` and `Show`, with the command runner passed in as a
   function. Pure decoding, tested on recorded JSON with private text removed.
2. `internal/git`: worktrees; per worktree the branch, commits ahead of and
   behind the default branch, and changed files, both committed since the merge
   base and uncommitted. Default branch from `refs/remotes/origin/HEAD`, falling
   back to `main`, then `master`.

**Verify**

- Tests cover: null worktree, missing field, plain-text error, server down.
- Git tests use temporary repos with untracked, renamed and deleted files, a
  detached worktree and a path with spaces.
- A test proves a scan leaves each worktree's index byte-identical.

**Guards:** every Git command is read-only. Every command has a timeout.

## Phase 2: Watcher, state and commands

> **How this serves the primary goal:** it keeps the answer current without the
> user or a model asking for it.

**Implement**

1. `internal/state`: joins threads to worktrees by path into one snapshot.
   Writes `state.json` atomically and appends changes to `events.jsonl`, in
   `~/.local/state/integrator/<owner>-<repo>/`.
2. "Needs you" is true when `waitingForInput` is set, `pendingRequestCount` is
   above 0, or the status is `failed`.
3. Refresh loop per spec §3: list every 5 s; `show` only for unsettled threads
   whose `updatedAt` changed, at most 4 at once; Git per changed worktree, at
   most every 30 s.
4. Commands: `start`, `status`, `state`, `stop`. `start` holds a file lock,
   which the system releases on a crash, so `status` is always truthful.

`update` and `--thread` belong to step 2, when the agent starts to write state.

**Verify**

- Table tests for the join: thread without worktree, worktree without thread,
  two threads in one worktree, thread that disappears.
- Fake clock tests for refresh limits.
- Kill with `kill -9`: `status` exits 1, and a restart keeps the history.
- T3 unreachable: the last snapshot stays, marked stale with its age.

**Guards:** no message is sent to any thread and nothing is written in a repo.

## Phase 3: Live page

> **How this serves the primary goal:** this is the page the user looks at.

Load the `impeccable:impeccable` skill before designing, and `PRODUCT.md`.

**Implement** in `internal/web`, one embedded page, no build step:

1. `GET /`, `GET /api/state`, and `GET /api/events` (server-sent events that
   send the full snapshot on change).
2. Page order: **Needs you**, **Map**, **History**. In this step the map is one
   row per worktree: agent and title, one-line activity (first line of the
   latest agent message), state, branch, ahead and behind, changed files, and
   age of the last update.
3. Selecting a row shows the last message, the file list and a link to T3.
4. Finished and settled threads collapse into one line with a count.
5. States for loading, no agents, T3 unreachable and connection lost.

**Verify**

- Handler tests, including a rejected foreign `Host` header.
- Thread text containing HTML is shown as text.
- Works by keyboard, at 400 px wide (T3's pane) and at full width, in light and
  dark, and with reduced motion. No state relies on colour alone.

**Guards:** listen on `127.0.0.1` only. No action buttons yet, not even disabled
ones. Insert text with `textContent`, never `innerHTML`.

## Phase 4: Package and skill

> **How this serves the primary goal:** one sentence in a thread opens the page.

**Implement**

1. `default.nix` copied from `skill-browser`, with `vendorHash = null` and the
   page's files added to the fileset. Add one line in `modules/home/dev.nix`.
2. `claude-files/skills/sestu-integrator/SKILL.md`: check `integrator status`,
   start it as a detached user unit (`systemd-run --user`, passing `PATH` so it
   finds `t3` and `git`), open the page in the preview pane, give the URL, and
   stop on request. It states that this version only watches.
3. One line in `readme.md` next to the other dev tools.

**Verify**

- `nixos-wsl` builds, through a subagent. New files are staged first, because
  flakes ignore untracked files.
- The skill is present in both the Claude Code and Cursor skill trees.

**Guards:** never switch the system: the user does that.

## Phase 5: Verification

> **How this serves the primary goal:** it checks the 5-second answer on real
> agents, not on test data.

1. `go test ./...`, `go vet ./...` and `gofmt -l .` are clean.
2. `rg` finds no `innerHTML`, no `0.0.0.0`, no `t3 thread send`, and no Git
   command that writes.
3. Live, with the user's agents: a new worktree thread appears within 10 s
   (success criterion 1, first half), and a waiting agent reaches "Needs you"
   within 10 s.
4. Measure CPU over 10 minutes with 5 worktrees, including one on `/mnt/y`. If
   it averages above 5% of one core, slow the refresh before going further.
5. The user looks at the page and answers "who does what, and does anything
   need me?" (success criterion 3).
6. Record what was learned in "Next steps", then plan step 2 right away.

### Results, 2026-12-27

- Built and tested on `nixos-wsl`. A new worktree shows after 5 s.
- **CPU:** 2.1% of one core with the page closed, 7.2% with it open and one busy
  agent, over 4.5 minutes each. Above the 5% target while open. Nearly all of it
  is `t3 thread list`, 0.4 s of CPU per call; a slower refresh would miss the 10 s
  target. Look for a cheaper T3 source in step 2.
- To save CPU, refresh is 8 s with the page visible and 30 s otherwise, and a
  busy agent's message is reread at most once a minute.
- **Not yet seen live:** an agent waiting for the user (covered by tests), and
  5 busy agents at once.

## Next steps (start right after step 1)

Behaviour is defined in the spec; this lists the work, what must be checked
first, and when each step is done. Each step gets its own detailed plan, written
when the previous one works. Tick items here as they land.

### Step 2: Predict (still read-only): built 2026-12-27

**Outcome:** the page warns about a conflict before the agents finish, and
shows how the integrator would route the work. Spec: §3, §4 Topics.

**Checked first**
- [x] Claude's built-in subagents are threads with a parent. Only the agent's
      T3 tool lists them, so the agent reports them.
- [x] A snapshot of this repo takes 0.3 s of CPU on `/mnt/y`, less on the Linux
      disk, and a comparison about 0.03 s. Both are skipped when nothing changed.
- [x] `t3 thread send` from a program reaches a thread. On a thread with an open
      question it would count as the answer, so that case is excluded.

**Built**
- [x] Snapshots of uncommitted work, with a copied index and a private object
      store. Untracked files above 5 MB are left out.
- [x] Pair classification: clear, close, conflict
- [x] `integrator update`, `state --brief` and `start --thread`
- [x] Wake-ups, grouped over 60 s, at least 3 minutes apart
- [x] Topics, planned routes, summaries and subagents, decided by the agent
- [x] Page: conflicts, dashed planned routes, summaries, subagents
- [x] Added on request: `--tailscale`, for the owner's account only

**Measured:** a conflict between two uncommitted edits shows 39 s after the
edit. CPU with the page open is about 9% of one core (40 s sample).

**Still open**
- [ ] A cheaper source than `t3 thread list` (0.4 s of CPU per call)
- [ ] Conflicts with the target branch itself, not only between worktrees

### Step 3: Route (first step that acts)

**Outcome:** the integrator reroutes agents and resolves routine conflicts
without the user. Spec: §4 Routing, Changing base, Stopping.

**Check first**
- [ ] Does a steered message reach a busy agent reliably, for Claude and for
      Cursor?
- [ ] Can a T3 subagent work in the integrator's existing integration worktree?
      `delegate_task` offers only the parent's checkout or a new one.

**Build**
- [ ] The approved consent exception in `core-rules.md`
- [ ] Integration branches and worktrees, one merge at a time
- [ ] Base-change message, confirmation through Git, reminder after 10 minutes
- [ ] Conflict subagents and their brief
- [ ] Page actions, with the per-run token: move, approve or reject a split,
      pause or resume, hold or release
- [ ] "Approve splits" switch per topic
- [ ] Rehearsal repo: 3 agents, 2 topics, 1 planned conflict

**Done when:** success criteria 1, 4 (conflict part), 7 and 8 pass in the
rehearsal repo.

### Step 4: Land (tests, PRs and merging)

**Outcome:** one tested PR per topic, with the heavy suite run once per batch.
Spec: §4 Tests, Landing.

**Check first**
- [ ] Which test and CI commands do the target repos use? Start with Airflow.
- [ ] How can a topic stacked on a squash-merged one be updated without a
      force-push and without false conflicts? Prove it in a temporary repo.

**Build**
- [ ] Test policy message, for running and new agents
- [ ] Test command discovery, confirmed once by the user
- [ ] One heavy run at a time, with results stored per Git tree and command
- [ ] Failed-test rerun to find the responsible branch
- [ ] One PR per topic; squash-merge in personal repos, stop at the PR elsewhere
- [ ] Cleanup list for finished branches and worktrees
- [ ] Page: test and PR status

**Done when:** success criteria 4 and 5 pass in the rehearsal, then on one
personal repo, then on one work repo.

### After V1

Listed in spec §13: agents outside T3 Code, other machines, colleagues'
branches, one integrator for several repos.
