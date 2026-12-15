# Plan: T3 Code thread animations

Spec: `docs/spec-t3code-thread-animations.md` (approved via autopilot, 2026-12-15;
open questions kept at their defaults: Settled stays grey, three Sonar kinds).

## Primary goal

Looking at the T3 sidebar, the user can tell what each thread is doing from its
motion alone, and sees a short one-time cue when a thread fails, wakes, finishes,
gets pinned, joins the working shelf or settles.

## Phase 0: Documentation discovery (done)

> **How this serves the primary goal:** the animations key on T3's real DOM, so
> the hooks must be read from the live app, not guessed.

Read in the T3 client bundle (`main-Dwu3ca9Y.js`, functions `UY`, `WY`, `GY`)
and in the live local app (preview, 11 rows):

- Status label: `span.inline-flex.items-center.gap-1.font-medium.<color>` inside
  the row; its own text node is the label, first child is the icon `svg`, an
  optional `span[aria-hidden]` timer follows. Example seen live:
  `text-info-foreground`, text `Woke`.
- Labels (English): Connecting, Reconnecting, Offline, Setting up, Working,
  Goal, Waiting, Approval, Input, Needs you, Request, Limited, Failed, Woke, Done.
- Color classes: info (setting up, working, goal, woke), muted (connection,
  waiting), warning (approval, limited), indigo (input, needs you), guest
  (request), error (failed), success (done).
- Thread key: `data-sidebar-row` = `<environmentId>:<threadId>` (stable across
  renames; the `aria-label` is not).
- Section: `li[data-thread-item]` → `data-sidebar-section` (active, pinned,
  working, snoozed, settled).
- Renaming: the row itself gets `aria-busy="true"` (card and slim/folder rows).
- Row CSS already uses `border … !important` and `box-shadow` (current-row
  stripe); `::before`/`::after` on rows are free.
- Label text changes without icon change (Setting up → Working → Goal), so the
  observer must also watch `characterData`; the elapsed-time timer then wakes it
  once a second while a thread is working (idle stays at zero).

Anti-patterns: don't match on Tailwind color classes for the kind (Input and
Needs you share one); don't key state on `aria-label`; don't use outward
box-shadow on rows (covers merged neighbors).

## Phase 1: Pure logic + tests

> **How this serves the primary goal:** the label → kind map and the "play once
> on change" rule decide what moves; tests pin them.

- `colors.js`: add `statusKind(text)` (label → kind id or null) and
  `changeTracker()` returning `seen(key, value) → boolean` (false on first
  sighting and on same value, true on a change).
- `test/colors.test.js`: cases for every label, unknown text, and the tracker.
- Verify: `node test/colors.test.js` passes.

## Phase 2: Content script

> **How this serves the primary goal:** puts the state on each row so CSS can
> animate it.

- In `update()`, per row: set `data-pc-status`, `data-pc-section`,
  `--pc-st` (label's computed color), and mark the label span
  `data-pc-status-label`. On a tracked change of a once-kind, add it to
  `data-pc-play` and remove it after 1.6 s.
- Observer: add `characterData: true` and `aria-busy` to the attribute filter.
- Writes only on change (same pattern as `setColor`).
- Verify: `node --check`; live preview shows attributes on rows.

## Phase 3: CSS

> **How this serves the primary goal:** the picked animations themselves.

- New section in `project-colors.css`, ported from the picker's `fx-*` rules:
  dashed pulse, grey hatching, barber pole, flowing tint, sonar ×3, blinking
  dot, pulse ring (inset overlay), typing dots (replace the icon only), hatching,
  red flash, glow (inset), green sweep, flip, slide in, float, fade to grey
  (+ held grey), title shimmer.
- Loops and one-offs inside `@media (prefers-reduced-motion: no-preference)`;
  still states (hatching, settled grey) outside it.
- Only transform, opacity, background-position, box-shadow, filter animate.
- Verify: preview with each kind forced via `data-pc-status` on real rows;
  merged-block gaps stay 0; reduced-motion emulation stops all motion.

## Phase 4: Verify and ship

> **How this serves the primary goal:** proves it works in the real sidebar.

- Tests, `node --check`, manifest unchanged.
- Live: real Woke row animates; forced kinds render; reload does not replay
  one-offs; 0 updates while idle.
- Spec Status → implemented; fold a line into the original spec.
