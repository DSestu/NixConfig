# Spec Delta: T3 Code thread animations

Status: implemented

Extends `docs/spec-t3code-project-colors.md` (same extension, same folder,
same reload loop). Picks made in `docs/t3code-thread-animations-picker.html`.

## Objective

Make each sidebar thread row show what its thread is doing through motion, so
the state can be read at a glance without reading the label. One animation per
status or placement, chosen by the user (table below).

## Current Behavior

- T3 shows a status as a colored label and an icon in each sidebar row. No
  attribute carries the status; only the label text does.
- The extension tints and merges rows per project (`data-pc-row`,
  `data-pc-first`, `data-pc-last`). It does nothing with status.

## New Behavior

### Picks

| Kind | T3 trigger | Animation | Runs |
|---|---|---|---|
| Connecting | label `Connecting` / `Reconnecting` | Dashed pulse (dashed border, breathing) | loop |
| Offline | label `Offline` | Grey hatching (still stripes, slow breathe) | loop |
| Setting up | label `Setting up` | Barber pole (moving striped bottom bar) | loop |
| Working | label `Working` | Flowing tint (tint band drifting across) | loop |
| Goal | label `Goal` | Sonar (two rings from the status dot) | loop |
| Waiting | label `Waiting` | Blinking dot | loop |
| Approval | label `Approval` | Pulse ring (ring growing from the row edge) | loop |
| Input | label `Input` | Typing dots (dot replaced by three bouncing dots) | loop |
| Needs you | label `Needs you` | Sonar | loop |
| Request | label `Request` | Sonar | loop |
| Limited | label `Limited` | Hatching (still stripes) | loop |
| Failed | label `Failed` | Red flash | once, on entering |
| Woke | label `Woke` | Glow | once, on entering |
| Done | label `Done` (unread) | Green sweep | once, on entering |
| Pinned | row enters section `pinned` | Flip | once, on entering |
| Working shelf | row enters section `working` | Slide in | once, on entering |
| Snoozed | row in section `snoozed` | Float | loop |
| Settled | row enters section `settled` | Fade to grey | once, on entering |
| Renaming | title has `aria-busy="true"` | Title shimmer | loop, while busy |

Exact label strings are confirmed against the live DOM in the plan's
discovery phase; the table uses the English strings from T3's `UY` function.

### Rules

1. **Detection.** The content script reads each row's status label text and
   sets `data-pc-status="<kind>"` on the row. It reads the section from the
   enclosing `li[data-thread-item]` and sets `data-pc-section`. The CSS keys
   every animation on these two attributes. Unknown text means no attribute
   and no animation.
2. **One-offs play on a change only.** The script remembers the last status and
   section per thread in memory. A one-off plays when the value changes from
   one it saw before. It does not play on page load, on a re-render, or when a
   row scrolls back into view.
3. **Status and placement together.** A row can have a status loop and a
   placement animation at the same time (for example a pinned thread that is
   Working). They must not cancel each other: placement one-offs use a
   separate layer from status loops (an overlay or a wrapper property), or the
   one-off finishes before the loop resumes.
4. **Fits the merged blocks.** No animation changes the row's size or position
   in the list. Rings and glows stay inside the row or the block outline, so
   neighbors in a merged project block are not covered.
5. **Color.** Each animation uses T3's own status color for that kind (info,
   warning, destructive, success, indigo, muted), read from the label's
   computed color, so it follows light and dark mode and the theme.
6. **Reduced motion.** With `prefers-reduced-motion: reduce`, no loop and no
   one-off runs. States with a still form keep it (Offline and Limited
   hatching, Settled grey); the others show nothing extra.
7. **Same reload loop.** CSS lives in `project-colors.css` (or a sibling file
   loaded the same way) and is fetched with `cache: "no-store"`, so a CSS-only
   change needs a T3 window reload, and a JS change needs Alt+Shift+R. No
   `nh` rebuild.

## Success Criteria

1. Each of the 19 kinds, when present in the live sidebar, shows its picked
   animation. Verified in the preview for every kind that can be produced or
   faked; each kind not observed live is listed as unverified.
2. A Done, Failed, Woke, Pinned, Working shelf or Settled one-off plays exactly
   once per change and not on page reload (checked by reloading with a Done
   thread in the list).
3. With reduced motion forced on, no animation runs (checked through
   `matchMedia` emulation in the preview).
4. Merged project blocks keep 0px gaps and no row moves when an animation
   starts or stops (measured as in #560).
5. Idle cost stays at zero: when no thread changes, the observer runs no
   update, as measured for V1.
6. Unit tests cover the label → kind mapping and the change detector
   (first sighting does not play, a change plays, the same value does not
   replay). `node test/*.test.js` passes.
7. **Unchanged:** project tint, card tint, merging, independent row dimming,
   the swatch, and T3's own label and icon stay as they are.

## Boundaries

Inherits the original spec's boundaries. Deltas:

- **Always:** animate only `transform`, `opacity`, `background-position`,
  `box-shadow` and `filter`; never change layout properties.
- **Ask first:** animating anything outside the sidebar (header, conversation,
  composer).
- **Never:** hide or replace T3's status label text (Input's typing dots
  replace the dot only).

## Out of Scope (Deferred)

- An on/off switch or per-kind choices in the UI: picks are fixed in CSS for now.
- Animations in the chat header or the conversation for the open thread.
- Sounds or desktop notifications on Done or Needs you.
- Non-English T3 locales: label matching is English only.

## Open Questions

1. **Settled: does the grey stay?** Default: the row fades to grey and stays
   grey while settled. Alternative: it fades and comes back.
2. **Several sonar kinds.** Goal, Needs you and Request all use Sonar, told
   apart only by color (blue, pink, teal). Default: keep it that way.
