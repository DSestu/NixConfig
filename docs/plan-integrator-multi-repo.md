# Plan: integrator for several repos

Spec: [spec-integrator-multi-repo.md](spec-integrator-multi-repo.md), approved
2026-12-27. Paths are relative to `modules/home/dev/integrator/`.

## Primary goal

The user looks at one page and knows, for all repos with running agents, who
needs them, what each integrator does, and what waits for work in another repo.

## Phase 0: facts

**How this serves the primary goal:** the later phases build on what T3, Git and
the program really offer, not on guesses.

Checked on 2026-12-27:

| Fact | Consequence |
|---|---|
| `state.json` holds the whole snapshot, written atomically on every change (`internal/watch/watch.go`, `publish`) | The page can read other repos from disk, no protocol between programs |
| A `flock` is dropped by the kernel on any exit (`main.go`, `lock`) | A lock file elects the program that serves the page |
| SIGUSR1 makes a watcher refresh (`main.go`, `kick`) | A click in another repo needs no HTTP call |
| `t3 thread show` has no `waitingForInput`; `t3 thread list` needs a project | A guest is read from the list of its home project, whose path is stored with the claim |
| `runs.json` keeps a landed topic after it left the plan | A link can be checked when the other integrator is stopped |
| `after` also merges the first topic's branch (`internal/ops/merge.go`, `after`) | This must be skipped for a topic of another repo |

Don't: add a dependency, call `t3` or `gh` from the page server, use
`innerHTML`, or build a path from what a click contains.

## Phase 1: one page for all repos (Go)

**How this serves the primary goal:** without it there are as many pages as
repos.

1. `internal/state/repos.go`: run record, lock check, list of running repos,
   "somebody looks" mark.
2. `internal/web/hub.go`: reads all repos while somebody looks, streams only
   what changed, stores a click in the right repo.
3. `page.go`: election by lock file, takeover, token, Tailscale.
4. `internal/watch/`: refresh rate from the mark; drop its own subscribers.

Check: `go test ./...`, with a test that runs two programs, kills the one that
serves and clicks again.

## Phase 2: the page

**How this serves the primary goal:** this is what the user looks at.

1. One snapshot per repo; "Asks you" over all of them.
2. Shared map with a lane per repo; the open repo below it.
3. With one repo, everything as before.

Check: screenshots with 1, 2, 4 and 7 repos at 1920, 1280 and 390 px, dark,
light and reduced motion; keyboard; no console errors; fix the 3 weakest points.

## Phase 3: linked topics

**How this serves the primary goal:** "waits for another repo" becomes a fact
the program enforces, not a remark.

1. `after: "owner/repo:topic"`: refuse unknown topics and circles.
2. `linked` in the snapshot, Blocked, wake-up, GitHub every 5 minutes.
3. `land` refuses until the other PR is merged; `merge` ignores the link.
4. `others` in `state --brief`.

Check: table tests of spec §6, with a fake `gh`.

## Phase 4: guest agents

**How this serves the primary goal:** an agent that works in two repos is
visible, by name, in both.

1. The claim of a thread of another project stores its home.
2. The watcher lists that home and joins the thread like its own.

Check: claim, busy in both, asks once, gone worktree.

## Phase 5: skill and docs

**How this serves the primary goal:** the integrators only link, report and
settle correctly when their instructions say so.

`sestu-integrator/SKILL.md`, `readme.md`, original spec, spec status.

## Phase 6: verification

**How this serves the primary goal:** proves it on real programs before it
replaces the running ones.

1. Full tests, `go vet`, `gofmt`; Nix build of the package.
2. Real programs in a separate state directory with throwaway repos.
3. CPU of the page and the programs, against spec §8.6.
4. Not possible here: the user's own 3-second check, and the rehearsal with real
   agents (spec §6), which must come before use on `airflow-dags`.

### Results (2026-12-27)

| Check | Result |
|---|---|
| Tests, `go vet`, `gofmt`, Nix build of the package | Pass |
| A fourth program shows up on the open page | 1.1 s (real programs, stand-in `t3`) |
| The program that serves the page is killed | Page back in 1.1 s, no reload |
| Page with 7 repos and 17 agents | 5.7% of a core |
| Programs, without the cost of `t3` | 1.4% of a core for three |
| `t3` itself | About 0.56 s of CPU per call, so about 19% of a core for four busy repos, plus one call a minute per working agent. With 20 working agents this can pass the 25% of §8.6 |
| Page at 390, 900, 1280 and 1920 px, dark, light, reduced motion, keyboard | Checked in Chrome with 1, 2, 4 and 7 repos, all quiet, one crashed |
| 3-second check, rehearsal with real agents and guests | Not done |
