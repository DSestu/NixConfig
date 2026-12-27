# Plan: integrator glance view

Spec: `docs/spec-integrator-glance.md` (approved 2026-12-27). Paths below are
relative to `modules/home/dev/integrator/` unless they start with `docs/` or
`modules/`.

## Primary goal

Looking at the live page on a side monitor for 3 seconds, without a click, the
user knows which agent needs them and for what, what the integrator is doing and
will do next, and what is stuck and on whom.

## Phase 0: Discovery (done, read from the code on 2026-12-27)

> **How this serves the primary goal:** every line on the page has to come from a
> fact that is really recorded, so the facts were looked up first.

**What exists, to build on**

| Need | Use |
|---|---|
| Agent state | `state.Join`, `internal/state/state.go:110`. It gets the full last message; only `Agent.LastMessage` is cut to 4000 characters |
| Snapshot assembly | `Watcher.publish`, `internal/watch/watch.go:385` |
| Waiting news | `waker.news` and `waker.since`, `internal/watch/wake.go`; owned by `Tick`, so `publish` may read them |
| Locked JSON files | generic `edit`, `internal/state/store.go:133`; `EditRun` shows the pattern |
| Commands | `Env.Merge`, `Sync`, `Test`, `Blame`, `Land` in `internal/ops/` |
| Unanswered decision | `unanswered` in `app.js:35`: no request in `controls.requests` with that `decision` |
| Usual test time | `testShare`, `app.js:188` |
| Page update that keeps focus | `rebuild`, `app.js:142` |
| Loop that survives a redraw | negative `animationDelay` in `moving`, `app.js:605` |
| Colours | `app.css:3`: cream is only "you", red only a collision, a hue is a topic |

**Traps**

- `NeedsYou` also blocks wake-ups (`wake.go`) and drives `Open()`. Never set it
  from a plain-text question.
- `publish` compares the whole snapshot to decide whether to send. Store start
  times, never "4 min", or it sends and writes on every tick.
- A turn that starts and ends between two ticks keeps the same `status`, so its
  message is read again only after `detailEvery` (1 minute). That breaks the
  15 s target.
- `EditRun` creates a run when there is none. A command record must not live in
  `Run`, or a topic that never merged gets an empty one.
- `body[data-lost]` pauses `.moving`, but nothing stops it when T3 is silent.
- `go` is not on `PATH`; `./dev.sh` provides it. Nix builds go through a
  subagent (`CLAUDE.md`).
- `TestNoHTMLSinks` rejects HTML sinks in the page: use `el`, `svg` and
  `textContent`.

## Phase 1: Mockup, and the user's choice

> **How this serves the primary goal:** the character and the pulse carry the
> message from a distance. Only the user can say whether they do.

This is the only phase that waits for the user, so it goes first. Phases 2 to 4
do not depend on it and can run meanwhile.

1. Load `impeccable:impeccable`. The visual direction exists already: the
   colours, font and shapes of `app.css`.
2. Build one HTML mockup, `docs/integrator-glance-mockups.html`, with invented
   agents and the real page's look: banner, "Asks you", graph, "Finished".
   Show 3 characters, each in its 6 states (spec §3.4), with real loops.
3. Show it to the user and get one choice.

**Verify:** all six states can be told apart in a greyscale still image. The
chosen character is written into the spec, §9.

**Don't:** touch `app.js` yet, or add a fourth looping thing.

## Phase 2: Detect "asks you"

> **How this serves the primary goal:** this is the "who needs me, and for what"
> half. Today a plain-text question shows as "Done".

1. `internal/state/asks.go`: `func asks(msg string) string` returns the matching
   sentence, up to 240 characters, or `""`. Rules: spec §3.1. Clean lines with
   the existing `marker` expression.
2. `Agent.Asks string` (`json:"asks"`), filled in `Join` from the full message:
   - Not settled, not archived, status `completed` or `idle`: the result of `asks`.
   - `NeedsReason` is `input` or `request`: the result of `asks`, else the last
     paragraph, up to 240 characters.
3. `Diff`: when `Asks` goes from empty to set without `NeedsYou`, add a
   `needs_you` event with "Asked you something". The page takes the waiting time
   from it (`waitingSince`, `app.js:304`).
4. `Brief`: add `asks`, so the skill sees it.
5. `readThreads`: also refresh an unsettled thread that is not busy as soon as
   its `UpdatedAt` changes, without waiting for `detailEvery`.

**Verify**
- `TestAsks`: at least 20 real endings, taken with `t3 thread show` and
  anonymised by hand: questions, "reply X", "Next: …", polite closers, questions
  in code or quotes, plain reports. No question missed, at most 1 in 5 reports
  flagged.
- `TestNeedsYou`: a plain question sets `Asks` and leaves `NeedsYou` false.
- `TestWake`: an integrator whose own message ends with a question is still woken.
- `TestLimits`: a short turn that ends with the same status is read on the next
  tick, and the number of `show` calls stays limited.

**Don't:** call a model, change `NeedsYou`, `Busy` or `Open`, or commit private
thread text as test data.

## Phase 3: Record running commands

> **How this serves the primary goal:** "Now" can only name a merge or landing
> that was recorded. Today only `test` leaves a trace.

1. `internal/state/store.go`:

   ```go
   // Doing is a command that is running now.
   type Doing struct {
   	Command string    `json:"command"` // merge, sync, test, blame or land
   	Topic   string    `json:"topic"`
   	Step    string    `json:"step"` // "queue", or for land: push, pr, checks, merge
   	At      time.Time `json:"at"`
   	PID     int       `json:"pid"`
   }
   ```

   `ReadDoing` and `EditDoing` on `doing.json`, a map by PID, through `edit`.
   `ReadDoing` leaves out processes that are gone (`syscall.Kill(pid, 0)`), and
   each edit removes them from the file.
2. `internal/ops/ops.go`: `e.doing(command, topic)` returns a function that
   changes the step and one that ends the record. Call it in all five commands
   after their first refusal checks, with the end deferred. `Test` and `Blame`
   show `queue` while they wait for `heavy.lock`.
3. A record that can't be written must not stop the command, like `e.event`.
4. Keep `Run.Testing`: the graph uses it.

**Verify**
- In `ops_test.go`: the record exists while a test command runs, and is gone
  after success, failure and refusal. A record with a dead PID is not returned.
- `TestLand`: the steps appear in order.

**Don't:** change what any command does, its output, or its order of checks.

## Phase 4: Work out Now, Next and Blocked

> **How this serves the primary goal:** this answers "what is the integrator
> doing, what comes next, and what is stuck on whom", from facts only.

1. `internal/state/glance.go`: `func Look(s Snapshot, doing []Doing, news News)
   Glance`, pure. It returns kinds, ids and times; the page makes the sentences.
   - `Now`: kind (`stopped`, `you`, `command`, `thinking`, `soon`, `idle`), a
     reason, the `Doing`, and when it started. First match wins, spec §3.3.
   - `Next`: action and topic, or null.
   - `Blocked`: kind, topic, agent, files. Those waiting for the user first.
2. Rules the spec leaves to the code:
   - A topic is ready to merge when a member that stopped has commits that are
     not in `Links[topic].Merged`; to test when all members are merged and
     `Run.Test` is missing; to land when it passed. "Closest to landing" means
     the furthest of these steps, then plan order.
   - "Hasn't committed" means: not busy, does not ask, and a file has
     `Uncommitted`.
   - When the integrator's own thread `Asks`, "Idle" gives that as its reason.
3. `Snapshot.Glance` (`json:"glance"`), set in `publish` before the comparison.
   Copy `waker.news` into `News` there.
4. Not in `Brief`: the agent has the facts themselves.

**Verify**
- `TestLook`: one case per row of both tables in spec §3.3, two topics blocked at
  once, no topics at all, and no integrator thread.
- `idle` always has a reason.
- `TestPublishOnChangeAndSlowSubscriber` still passes: a running command alone
  causes no new snapshot on each tick.

**Don't:** put sentences or durations in the snapshot, or let the skill write
these lines.

## Phase 5: Banner and the two lists

> **How this serves the primary goal:** this puts the answers on screen, large
> enough to read from the user's chair.

Files: `internal/web/page/index.html`, `app.js`, `app.css`.

1. Banner at the top: Now at 28 px or more on a monitor, Next and Blocked at
   18 px or more. Times use `stamp`, so they count on without a snapshot.
2. "Asks you" replaces the sentence in `#say`; keep its `role="status"`. One row
   per agent and per open decision, longest wait first: name, question, waiting
   time, "Answer in T3" or the option buttons. Decisions move here from
   `#choices` and the columns. Empty: one quiet line, "Nothing needs you".
3. `groupOf`: an agent with `asks` belongs to "needs". `doing(a)` shows its
   question. The tab title counts them.
4. "Finished": an open list of agents that stopped, are not settled and don't
   ask, newest first, 5 and then "and N more". The closed list at the bottom
   keeps only settled threads.
5. Delete what this replaces, such as `renderSay` and the "live, planning" text.

**Verify:** sample snapshots for each case, served from the scratchpad with a
small local server that answers `/api/events`; not committed. View at 2560,
1280 and 390 px, light and dark, and with 0, 1 and 8 agents asking. Keyboard
focus survives an update. `go test ./internal/web/` passes.

**Don't:** add a library, a new colour for a meaning that has one, or a click
that is needed to read any of the three answers.

## Phase 6: Character and motion

> **How this serves the primary goal:** movement is seen from the corner of the
> eye before any text is read.

1. The chosen character as one SVG element outside the columns, so redraws
   don't restart it. Its place comes from `glance.now` and the measured position
   of the matching step row; it travels with `transform` in under 1 s. Update it
   on resize and when a column opens.
2. One loop per action, spec §3.4. Idle and stopped have none.
3. The pulse on "Asks you" rows and on the matching cards. One shared rhythm.
4. One attribute on `body` stops all loops: set when contact is lost **or** T3 is
   silent. It replaces the `data-lost` rule for `.moving`.
5. Reduced motion: loops off; states differ by shape and label.

**Verify**
- With 10 agents and all three loops, the page uses less than 10% of one CPU core
  over 60 s in Chrome. If the flowing dashes cost too much, change those first.
- A new snapshot every second does not make a loop jump.
- Screenshots of all six states, with and without reduced motion.
- `rg 'animation:.*infinite' app.css` shows only the three loops and the loading
  screen.

**Don't:** animate layout properties, or loop anything outside spec §3.5.

## Phase 7: Skill, live check and documents

> **How this serves the primary goal:** it proves the 3 seconds with the user, on
> real agents, and keeps the integrator from talking over a question.

1. `modules/home/dev/claude-files/skills/sestu-integrator/SKILL.md`: extend the
   "Never message a thread that `needsYou`" rule to `asks`, with the one commit
   exception of spec §6. It reaches Cursor through the same skills tree.
2. `./dev.sh restart`, then open the live sestudio page. This restarts the
   user's running integrator: say so first.
3. Check spec §7 one by one and write the measured values below. Criterion 1
   needs the user, in 3 situations.
4. List the 3 weakest points of the page and fix them.
5. Fold the result into `docs/spec-integrator.md`, and set the delta spec to
   `Status: implemented`.
6. Full `go test ./...`, `go vet ./...`, `gofmt -l .`, and a Nix build through a
   subagent. Show the diff, then wait for "commit".

**Verify:** every criterion of spec §7 has a result here, including those that
failed or could not be checked.

### Results

2026-12-27, numbers from spec §7:

| # | Result |
|---|---|
| 1 | **Open.** Needs the user, on the live page |
| 2 | Tested with a fake T3 (`TestShortTurn`). **Open** on the live page |
| 3 | Met on 30 anonymised endings (`asks_test.go`) |
| 4 | Record present during a run and gone after success and errors, tested. **Open** on the live page |
| 5 | Met: every idle case has a reason (`glance_test.go`) |
| 6 | **Not met** in headless Chrome without a GPU: 23 to 45% of a core with 10 agents. The old page costs the same (37 to 39% in the same runs). Almost all of it is the dashes along the lines; all other loops together take 3 to 6%. Not measured with a GPU |
| 7 | Met |

Viewed with sample data at 2560, 1920, 1280 and 390 px, light, dark and reduced
motion. Loops and keyboard focus survive updates; no loop runs when T3 is silent
or motion is reduced.

Three weakest points, fixed: Weaver too small in a narrow column, the ring
covering the next card, two lists named "Finished".

## Order

Phase 1 can run beside 2, 3 and 4. Phases 2 and 3 are independent; 4 needs both.
Then 5, 6 and 7 in order.
