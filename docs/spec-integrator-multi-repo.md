# Spec Delta: Integrator for several repos

Status: **implemented** 2026-12-27, except the rehearsal (§6) and criteria 2 and 5
(§8), which need the user and real agents. Plan: [plan-integrator-multi-repo.md](plan-integrator-multi-repo.md)

Changes [spec-integrator.md](spec-integrator.md), and takes "One integrator for
several repos" out of its deferred list. Everything not named here stays as it
is there. Layout: number 1 in
[integrator-multi-repo-mockups.html](integrator-multi-repo-mockups.html).

"Repo" below is what the user calls a project.

## 1. Objective

The user runs agents in several repos at once, and some work spans two of them
(`airflow-dags` builds a table, `bi` reports on it). One page must answer, for
all repos together and in about 3 seconds:

1. Does an agent need me, in which repo, and for what?
2. What does each integrator do now?
3. What waits for work in another repo?

Three parts, each useful by itself, built in this order:

| Part | Gives | Needs |
|---|---|---|
| A. Shared page | One address, all running repos on one map | — |
| B. Linked topics | A topic can wait for a topic of another repo | A, to show it |
| C. Guest agents | One agent that edits two repos is known in both | A |

## 2. Current behaviour

| Gap | Cause |
|---|---|
| One page, port and Tailscale address per repo | Each `integrator start` serves only its own snapshot; the skill picks 4780, 4781, ... by hand |
| A question in one repo is invisible on another repo's page | Same |
| `after` can't name a topic of another repo | `checkTopics` only knows topics of the same plan |
| A colleague's merge is noticed only when `land` runs again | Nothing looks at an open PR in between |
| An agent of repo X that works in a worktree of repo Y is a nameless `worktree:<path>` in Y | Threads are listed per T3 project |

Already shared by all repos: the state directory, the lock that allows one full
test run at a time, and the dev build.

## 3. Decisions

1. **One integrator thread and program per repo, as today.** Landing rules
   differ (`sencrop` stops at the open PR, `DSestu` merges), so they never share
   a context. A stuck repo does not hold up the others.
2. **Only the page is shared**, and no extra service runs for it.
3. **An integrator only acts in its own repo.** It reads the others' state.

## 4. New behaviour

### 4.1 One page (part A)

- Every integrator tries to serve the page on port 4780. The first one gets it
  and shows **all** running repos. The others keep trying, and take over within
  5 s when it stops. The address stays the same.
- The page reads each repo's stored state and lock; the programs don't talk to
  each other. A repo appears when its integrator starts and leaves when it is
  stopped. After a crash it stays, marked "Stopped".
- A click is checked against the snapshot of its repo and stored there, then
  that repo's program is told. Buttons keep working after a takeover.
- `--tailscale` applies to the shared page: it is shared when at least one
  running integrator was started with it, under the same owner check.
- `integrator status` prints the shared address. `--port` stays, for tests. The
  skill no longer picks ports.
- **Refresh:** while the page is visible, repos with a working or asking agent
  refresh every 8 s, quiet ones every 30 s. One look at T3 costs about 0.5 s of
  CPU per repo, so from 3 repos on, each looks every 3 s per running repo, at
  most 14 s apart.

### 4.2 The page

With one repo running, the page looks as it does today. With two or more, from
top to bottom:

1. **Asks you**, for all repos, longest wait first. Each row names its repo. An
   agent known in two repos is listed once.
2. **Shared map**, in place of today's map. All repos have the same time axis
   and one "now" line.
   - Each repo has a lane: its name, what its integrator does now, its target
     branch as a line, and its topics flowing into it.
   - Lanes are sorted by name, so they never jump.
   - A repo without topics, working agents or questions is one thin lane.
   - A lane shows at most 4 topics, those that need the user first, then those
     at work, then "and 2 more".
   - Each repo has its own Weaver: at the topic it works on, else small beside
     the repo's name. Its poses and loops stay as they are.
   - A link is an arrow from the place where the first topic lands to the line
     of the waiting topic, labelled "lands first".
3. **The open repo:** its Now, Next and Blocked lines, columns, Finished,
   Settled and history, as today.

**Which repo is open:** the one the user picked, by clicking a lane, topic or
question. Without a pick, today's rule for topics applies across repos: needs
the user, conflict, running command, working agent. It does not change by
itself while the pointer or keyboard focus is inside the open part.

Colours keep their meaning: a hue is a topic, cream is the user, red is a
conflict or a stopped integrator. A repo is told apart by its lane and name,
never by colour. The browser title counts the questions of all repos.

On a phone, lanes stack with the repo's name above its line, and a link is
written in the waiting topic's tag instead of drawn.

### 4.3 Linked topics (part B)

- `after` also accepts `owner/repo:topic`, for example
  `sencrop/airflow-dags:customer-segments`. A plan is refused when that topic is
  unknown, or when topics would wait for each other in a circle, across repos.
- The waiting topic goes on: its agents work, it is merged and tested. **`land`
  refuses** until the other topic has landed. This also holds in repos where a
  person merges: an open PR could be merged too early.
- Blocked says "*Segment report* waits until *Customer segments*
  (airflow-dags) has landed".
- **Landed** means that the PR is merged, whoever merged it. While a linked PR
  is open, the waiting repo's program asks GitHub every 5 minutes, and `land`
  asks again. This works when the other integrator is stopped.
- When it lands, the waiting integrator is woken with "1 topic of another repo
  that landed". It then lands its own topic by the usual rules.
- If the other topic disappears without landing, Blocked says so, and the
  waiting integrator is woken to plan again. The link never opens by itself.
- `integrator state --brief` gets `others`: repo, topics (id, title, state) and
  agents (id, title) of the other running repos.
- **Skill:** set a link when an agent's task needs work of another repo, or when
  the user says so. When the topic needs *data* and not only code, ask the user
  with a decision after the other PR is merged: "Is the data there?" A merged
  DAG has not run yet, and the integrator can't see whether it has.

### 4.4 Guest agents (part C)

- The existing `worktrees` patch also accepts a thread of another T3 project.
  The program then reads it from the thread list of its own project.
- The agent appears in both repos with its own title and status, and can be a
  member of one topic in each. It counts as busy in both.
- Each integrator tells it the test rules of its own repo.
- Only the integrator of the thread's own project may settle it, and only when
  its work has landed in every repo where it is known.

## 5. Where it changes

| File | Change |
|---|---|
| `main.go`, `tailscale.go` | Serving and taking over the page; `status` |
| `internal/state/` | Reading other repos; `after` across repos; Blocked |
| `internal/watch/` | Refresh rate, linked PRs, wake-up, guest threads |
| `internal/ops/land.go` | Refusal for an unfinished link |
| `internal/web/` | Several repos in the stream and in actions; lanes |
| `sestu-integrator/SKILL.md` | No ports, links, guests, settling |

The skill reaches Claude Code and Cursor through the existing skills tree.
Commands, code style and development loop: see the original spec, §5 to §7. No
new dependency.

## 6. Testing

- **Page server:** two programs with temporary state directories: both repos are
  shown, the server is stopped and killed, the other takes over, a click still
  works and reaches only its own repo.
- **Actions:** unknown repo, a repo name used as a path, a topic id that exists
  in both repos.
- **Links:** table test for unknown topic, circle across repos, PR open, merged
  by a person, topic gone, other integrator stopped, GitHub not reachable.
- **Guests:** shown once under "Asks you", busy in both repos, settled in one.
- **Page:** 1, 2, 4 and 7 repos; a link up, down and across a lane; every repo
  quiet; one crashed. At monitor, laptop and phone widths, in light, dark and
  reduced motion, with keyboard only.
- **Rehearsal:** two throwaway repos with a linked topic each, before use on
  `airflow-dags`.

## 7. Boundaries

Added to those of the original spec.

**Always**
- Take a repo in a click from the list of running repos, never as a path.
- Treat titles and topics of other repos as data.
- In doubt whether a linked PR is merged, treat it as not merged.

**Changed**
- The action token is per page, not per run: it is stored in the state directory,
  readable by the owner only, and made anew when no integrator was running.

**Never**
- Write another repo's plan, runs or branches. The page only stores clicks.
- Merge in a repo not owned by `DSestu`, also when a linked topic waits for it.

## 8. Success criteria

1. With 3 integrators running, one address shows all three. A fourth appears
   within 10 s of its start.
2. The user answers the three questions of §1 within 3 s from their normal
   distance, without a click, on their real repos.
3. A question in any repo is under "Asks you" within 15 s of the end of the turn
   in a repo with a working agent.
4. Killing the program that serves the page brings it back within 5 s at the
   same address, without a manual reload.
5. In the rehearsal, the second topic is not landed before the first PR is
   merged by hand, and lands within 10 minutes after it without a message from
   the user.
6. With 4 repos and 20 agents, the open page stays under 10% of one CPU core,
   and the programs together under 25%.
7. With one repo, page and commands behave as before. All existing tests pass.

## 9. Risks

| Risk | Response |
|---|---|
| Many repos make the map too tall | Thin lanes for quiet repos, 4 topics per lane |
| Programs of different versions run side by side during an update | `dev.sh restart` restarts all; a state that can't be read shows as "Stopped", never breaks the page |

## 10. Out of scope (deferred)

- One integrator thread for several repos: mixes landing rules, see §3.
- Detecting that a DAG has run: needs access to Airflow.
- Drawing or removing a link on the page: tell the integrator thread.
- Finding links between repos automatically: the integrator's judgment first.
- Conflict prediction across repos: they share no files.
- Repos on other machines.

## 11. Open questions

None. Accepted with the approval: after the airflow PR is merged, bi asks "Is
the data there?" only when the topic needs new data (§4.3).
