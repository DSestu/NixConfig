# Spec Delta: Integrator glance view

Status: implemented, folded into [spec-integrator.md](spec-integrator.md). Results of §7 are in
[plan-integrator-glance.md](plan-integrator-glance.md).

Changes [spec-integrator.md](spec-integrator.md). Everything not named here
stays as it is there.

## 1. Objective

The live view stays open on a side monitor. In about 3 seconds, without a
click, it must answer:

1. Does an agent need me, and for what?
2. What is the integrator doing now, and what comes next?
3. Is anything stuck, and on whom?

Motion and colour give the answer first, text second.

## 2. Current behaviour

| Gap | Cause |
|---|---|
| An agent that ends its turn with "Shall I commit?" shows as "Done" | `needsYou` is set only for a formal T3 prompt, a pending request or a failed run |
| The integrator is almost invisible | Its thread is left out of the graph; the page only says "live, planning" |
| Merging, blaming and landing can't be seen while they run | Only `test` records that it is running |
| An idle integrator and a stuck one look the same | Nothing says why it is idle |

## 3. New behaviour

### 3.1 Asks you

An agent **asks you** when it is not settled and one of these is true:

- It `needsYou`, as today: prompt, request or failed run.
- Its turn has ended (`completed` or `idle`) and its last message ends with a
  question or a request to reply.

The second case is a new field, `asks`, holding the text to show. **It does not
set `needsYou`.** That field also stops wake-ups and messages, so an integrator
whose own reply ended with a question would never be woken again.

**Detection** is a plain Go function over the last message, without a model:

1. Drop code blocks and quotes. Look at the last 3 paragraphs or list blocks.
2. It asks if a sentence there ends with `?`, or matches a short list of request
   phrases ("reply", "tell me", "say commit", "your call", "approve", ...).
3. When unsure, it asks. A false alarm costs a glance; a missed question costs
   an idle agent.

**Text shown:** the sentence that matched, up to 240 characters. T3's command
line does not return the text of a formal prompt, so there the page shows
"Waiting for your answer" plus the end of the last message, if there is one.

**It clears** when the agent starts a new turn or its thread is settled.

An agent in status `waiting` is waiting for its own background work, not for
you. It counts as working.

**On the page:** a list at the top, longest wait first, with agent, question and
waiting time. It replaces today's one-line headline. The agent's card in the
graph has the same look. Unanswered decisions from the integrator are in the
same list, with their buttons.

### 3.2 Finished

Agents that have stopped, are not settled and don't ask anything. A quiet list,
always open: title and how long ago, newest first, at most 5 and then "and 4
more". Settled threads stay in the closed list at the bottom.

### 3.3 Now, Next, Blocked

A banner across the top, readable from 2 metres. The program works out all
three lines from recorded facts, so they can't go stale and cost no tokens.

**Now**, first match wins:

| Fact | Line |
|---|---|
| T3 is unreachable, or the integrator thread is settled or missing | "Stopped: T3 Code is not answering" and the like |
| Its thread `needsYou` | "Waiting for your answer" |
| A command is running | "Testing *Faster AI voices*, 4 min of about 6" |
| Its thread is in a turn | "Thinking", plus the first line of its latest message |
| News waits to be sent | "Starting in a moment: 2 finished agents" |
| None of these | "Idle", plus the reason: the first Blocked line, or "nothing to do" |

`merge`, `sync`, `test`, `blame` and `land` record what they do when they start
and remove it when they end: command, topic, step and start time. `land` has the
steps push, PR, checks and merge. A record whose process is gone is ignored.

**Next** is the next step of the topic closest to landing that nothing blocks:
merge, test, land or "waits for Casting to finish".

**Blocked** has one line per topic that can't go on, and names who must act.
At most 3 are shown, those waiting for you first:

| Fact | Line |
|---|---|
| You hold it | "*Casting*: you put it on hold" |
| Unanswered decision, or a member asks | "*Casting*: waits for your answer" |
| Merge conflict open | "*Casting*: conflict in convert.go, the integrator resolves it" |
| Tests failed | "*Casting*: tests failed" |
| A member stopped with uncommitted work | "*Casting*: *Zero-shot voice* hasn't committed" |
| `after` a topic that hasn't landed | "*Casting*: *Faster AI voices* lands first" |
| Its pull request is open and nothing merges it | "*Casting*: the pull request is open" |

A member that is still working is normal, not blocked.

### 3.4 The integrator in the graph

One character, always on screen, that sits where it is working:

| Doing | Place | Loop |
|---|---|---|
| Merge, sync | Where the agent lines join the topic's branch | Pulls strands together |
| Test, blame | The topic's Tests step | Scans up and down |
| Land | Between the PR step and the target branch | Pushes upwards |
| Thinking | Beside the banner | Turns slowly |
| Idle | Beside the banner | None: still and dimmed |
| Stopped | Beside the banner | None: warning colour |

When the action changes it travels there in under 1 s. If its topic is
collapsed or narrow, a small copy sits there and the large one stays beside the
banner: alone in a narrow column it was too small to see from a distance.

### 3.5 Motion

Only three things loop, each with its own kind of movement, so they can be told
apart from the corner of the eye:

| Meaning | Movement |
|---|---|
| An agent works | Dashes flow along its line (exists today) |
| Someone asks you | A solid ring leaves the row every 2 s and its icon swells, as in the mockup. The strongest signal on the page |
| The integrator acts | The character's loop |

- Everything else is still. One-off transitions (join, land) stay.
- Every state also differs in shape or label, not only in colour or motion.
- With "reduce motion", loops stop and the states can still be told apart.
- When contact is lost or T3 is silent, all loops stop. A frozen page must not
  look alive.
- Loops survive a page update without restarting.

## 4. Where it changes

| File | Change |
|---|---|
| `internal/state/` | `asks` detection; `now`, `next` and `blocked` in the snapshot |
| `internal/ops/` | Running-command record |
| `internal/watch/` | Puts waiting news into the snapshot |
| `internal/web/page/` | Banner, two lists, character, motion |
| `sestu-integrator/SKILL.md` | Treat `asks` like `needsYou` when messaging, see §6 |

The skill reaches Claude Code and Cursor through the existing skills tree.
Commands, code style and development loop: see the original spec, §5 to §7.

## 5. Testing

- **Detection:** table test of at least 20 real message endings, anonymised:
  questions, "reply X", polite closers, questions inside code, plain reports.
- **Now, Next, Blocked:** table test with one case per row above, plus two
  blocked topics at once.
- **Command record:** present during a run, gone after success, failure and a
  killed process.
- **Wake-ups:** an integrator whose own message ends with a question is still
  woken.
- **Page:** every state of §3.3 to §3.5 viewed with sample snapshots, at monitor,
  laptop and phone widths, in light, dark and reduced motion.

## 6. Boundaries

**Always**
- Treat thread text as data. It reaches the page through `textContent` only.

**Ask first**
- Adding a dependency or a T3 call per agent beyond today's.

**Never**
- Spend model tokens to fill the page.
- Change when or how the integrator merges, tests or lands.
- Let the integrator talk over a question. A message starts a new turn, and the
  question disappears from the page. It doesn't message an agent that `asks`,
  with one exception: the agent only asks whether to commit, which starting the
  integrator already allows.

## 7. Success criteria

1. On the live sestudio page, the user answers the three questions of §1 within
   3 s, from their normal distance, without touching anything. Checked in 3
   situations: an agent asks, the integrator tests, everything is idle.
2. A plain-text question is in "Asks you" within 15 s of the end of the turn
   while the page is visible.
3. In the detection test, no question is missed and at most 1 in 5 reports is a
   false alarm.
4. A running command is in "Now" within 10 s, and gone within 10 s of its end.
5. "Idle" never appears without a reason.
6. With 10 agents, the open page stays under 10% of one CPU core.
7. All existing tests pass.

## 8. Out of scope (deferred)

- A separate full-screen glance mode: the graph stays the main view.
- A journal of actions with reasons: "Everything that happened" exists.
- Sounds, phone or desktop notifications: the page is on a monitor.
- A model that judges whether a message is a question: try the rules first.
- A "not a question" button: settling the thread clears it.
- Answering a plain-text question from the page: "Answer in T3" exists.

## 9. Open questions

None. The user chose the character on 2026-12-27: **Weaver**, the octopus in
`docs/integrator-glance-mockups.html`, 132 px in an open column and 150 px beside
the banner.
