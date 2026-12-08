# Plan: Project board redesign (mockup → KWin effect)

Source of truth for behaviour: the approved mockup
`.impeccable/mocks/decision/deck-film-live.html` (open the `.standalone.html`
copy in a browser). Function names below (`linkSvg`, `endDrag`, …) refer to it.
Code under change: `modules/home/kde-switcher/effect/contents/ui/main.qml`
(called **M** below; line numbers as of commit `36dd3dd` + the uncommitted zoom diff).
Previous plan for the shipped board: `tasks/plan-project-switcher.md` (all done).

## Primary goal

Meta+Space opens a board that looks and behaves like the approved mockup.
- **Left:** a rail of project cards, each showing its 3×3 desktops.
- **Centre:** the current project's desktops, with live window thumbnails.
- **No right panel.**
- **Hovering a window** shows where else it lives.
- **Clicking a window** goes to it.
- **Dragging a window** moves it, and Ctrl+drag adds it.

A window can sit on different desktops in different projects, and the board
keeps that placement every time David switches project.

## Decisions carried in from the mockup review

1. **Plain drag moves; Ctrl+drag adds.**
   - Holding over a project card for 450 ms opens that project, with or without Ctrl.
   - **In the starting project:** Ctrl-sweeping desktops adds or removes them.
   - **In another project:** a drop puts the window on that one desktop.
     - Plain: that project only.
     - Ctrl: added to that project, and left untouched everywhere else.
   - **Release on a project card:**
     - Plain: move to that project.
     - Ctrl: add that project.
     - Desktops swept on the way are ignored.
2. **Desktops are per project.** Adding a window in project B never mirrors
   onto its desktops in project A (mockup data model `w.dk = {project: [desktops]}`).
3. **Drag feel: Magnet.**
   - The ghost follows the pointer and tilts with speed.
   - Over a target it leans 30 % toward it and shrinks to its landing size.
   - On drop it flies 300 ms into its new slot, or home on cancel.
   - Reduced motion: no tilt, lean or lag; a 120 ms fade.
4. **Links:** Branch A threads, faint (0.18) for every linked window.
   - Hover a window: its threads go solid, the others hide, its copies get an
     outline, and desktops and projects that don't hold it are dimmed.
   - The thread starts from the copy with the shortest total length.
   - Threads track their anchors during animations.
5. **Mouse:**
   - Click (delayed 250 ms) goes to that project and desktop, then closes the board.
   - Double-click puts the window on all desktops (cancels the click).
   - Middle-click removes it from this spot (closes it if it was the last).
   - Ctrl+middle-click closes it everywhere.
   - Hovering a project card for 150 ms shows that project.
6. **Keyboard:**
   - ↑↓ projects, →← desktops, Tab/Shift+Tab windows.
   - On a focused window: Enter go, 1–9 move to that desktop, 0 all desktops,
     Del remove here, Ctrl+W close.
   - F2 rename, Del delete project, Ctrl+Z undo, Esc back / close.
7. **The right window panel is deleted**, not hidden.

## Phase 0: Documentation discovery (done)

> **How this serves the primary goal:** every later phase writes QML against
> KWin 6.6.5 (the installed version). Building on APIs that don't exist wastes
> the build-and-reload loop, which is slow here.

**Allowed APIs:** everything in `tasks/plan-project-switcher.md` Phase 0, plus:
- **`Window.desktops`** (`QList<VirtualDesktop*>`, writable, `[]` = all) and
  **`Window.activities`** (`QStringList`, writable, `[]` = all).
  - KWin collapses a list that holds every activity into `[]`.
  - The setter is a no-op while the activity service isn't running.
  - Source: kwin `src/window.h` 308–354, `src/window.cpp` 711, 3140–3260.
- **No per-activity desktops in KWin.** A window shows on activities × desktops
  (`workspace.cpp` 1057–1157). Decision 2 must be emulated (Phase 1).
- **`Window.internalId`** (`QUuid`, constant for the window's lifetime; new after
  a KWin restart).
- **`Workspace.onCurrentActivityChanged(id)`** (`workspace_wrapper.h` 107), already
  used at M:288.
- **Drag:** keep the repo's `MouseArea` + `preventStealing` + threshold pattern
  (M:694–723). Read modifiers from `mouse.modifiers & Qt.ControlModifier`;
  catch a Ctrl press without motion in `handleKey` (`Qt.Key_Control`).
  Upstream `WindowHeapDelegate.qml` (DragHandler + `Drag.keys`) is not used here.
- **Thumbnails:** `KWinComponents.WindowThumbnail { client: window }` (M:674–677).
  `DesktopBackground { output }`, where `output` is required (M:640–646).
- **Window lists:** `WindowFilterModel { activity; desktop }` per cell (M:655–661).
- **Colours:** Kirigami theme only. Each project's accent colour is a fixed hue
  derived from a hash of its activity id, mixed toward
  `Kirigami.Theme.highlightColor` with `Kirigami.ColorUtils`. Never a hard-coded palette.

**Anti-patterns:**
- No `Qt.labs.settings` or `QtCore.Settings`; they are unverified inside a SceneEffect.
- No `DropArea`; the existing code uses manual hit-testing.
- No assumed `WindowFilterModel` properties beyond `activity`, `desktop`,
  `windowType`, `minimizedWindows`.
- No `onAllDesktops` writes; use `desktops = Workspace.desktops` or `[]`, matching M:240.

**Unverified (check in Phase 1):**
- Whether changing `desktops` right after an activity switch makes windows flicker.
- `QtQuick.Shapes` availability for threads. Fallback: `Canvas`.

## Phase 1: Per-project desktops (risk first)

> **How this serves the primary goal:** decision 2 is the only behaviour KWin
> can't do natively. If emulating it flickers or fights KWin, the drag
> semantics change, so prove it before building any UI on it.

**What to implement**, in M as a small non-visual block near the other state (M:17–60):
- `property var placement: ({})`, shaped `{ internalId: { activityId: [desktopId, …] } }`.
  Only windows the board gave per-project desktops get an entry. Every other
  window keeps KWin's normal behaviour.
- `property string lastActivity`.
- In `onCurrentActivityChanged` (M:288), in this order:
  1. Record the current desktops of each mapped window under `lastActivity`.
     This keeps placement in sync when David moved a window with normal KDE
     tools (no per-window signal wiring).
  2. For each mapped window that holds an entry for the new activity, set
     `w.desktops` to it.
  3. Set `lastActivity = id`.
  4. Prune entries whose window no longer exists (`Workspace.windows`).
- `setPlacement(w, {activity: [desktops]})`. It writes `w.activities = keys`
  and `w.desktops = map[current or first]`, then stores the entry. If every
  activity has the same desktops, it drops the entry (plain KWin can express that).
- **Undo:** extend `remember()`/`undo()` (M:213–242) to snapshot and restore the
  window's `placement` entry.
- **When switching through the board** (`switchTo`, M:130–136): apply the
  target activity's desktops to mapped windows that are *not* on the current
  activity *before* setting `Workspace.currentActivity`. Those windows are
  hidden, so no flash.

**Docs to copy from:** `dropOnDesktop` (M:272–280) for converting desktop ids to
`VirtualDesktop` objects; `setActivities` (M:208–212); mockup `dkOf`, `wire`
and the `endDrag` `done(dk, msg)` shape.

**Verification:**
- [ ] `qmllint` (`/usr/bin/qmllint`) on M shows no new errors. Expect noise
      from unknown `org.kde.kwin` types.
- [ ] Install through a subagent (Phase 7 command), then reload the effect.
- [ ] Use the existing board UI to put a test window (Konsole) in projects A
      and B. In B, drop it on desktop 3. Expected: in A it stays on desktop 1;
      after switching to B it is on desktop 3.
- [ ] Switch A↔B five times with Meta+Space and with the Plasma activity
      switcher. Note any visible flash, and record the result in this plan.
- [ ] `journalctl --user -b | grep -i "main.qml"` shows no QML warnings from M.

**Anti-pattern guards:**
- Don't persist the map to disk in V1; `internalId` dies with KWin anyway.
- Don't write `activities` from inside the activity-changed handler, which
  would loop.

## Phase 2: New layout, panel removed

> **How this serves the primary goal:** this is the visible redesign: rail of
> mini-desktop project cards, a roomy desktop grid and a key-hint bar. It also
> deletes the right panel the review rejected.

**What to implement:**
- **Delete** the right panel (M:741–831) and every reference to it:
  `selectedWindow` panel state, `windowFocus` panel paths, and its key handler
  (M:753–766). The `RowLayout` (M:426) becomes rail + grid.
- **Rail:** replaces the `ListView` delegate (M:470+). Each card has:
  - a mini 3×3 desktop grid: per desktop, a tiny `DesktopBackground` plus a
    `WindowFilterModel` (activity, desktop) of small thumbnails, the same pattern as M:640–677;
  - a colour dot, the name, and a window count.
  - The current card gets an outline in `Kirigami.Theme.highlightColor`.
  - Keep the search field (M:454) at the top and the inline rename (M:546).
  - Keep the "Create" row as a dashed "+" card.
- **Header** above the grid: colour dot, project name, a "HERE" chip when it
  is the running activity, and the window count.
- **Grid:** keep the `Repeater` over `Workspace.desktops` (M:612) with
  `desktopGridWidth` columns. Give cells gaps, radius from
  `Kirigami.Units.cornerRadius`, desktop number bottom-left, and "· here" on
  the current desktop. The thumbnail layout scales to the screen geometry as
  today (M:666–669).
- **Key-hint bar** at the bottom: one line with no wrapping, the same text as
  the mockup's `.keys` when nothing is focused.
- Keep the uncommitted zoom open/close (`gridHost`, `focusRect`, M:34–52 and
  M:348–372). The rail and hint bar fade with `gridVal`.

**Docs to copy from:** mockup `render()`, `deskEl()` and the strip card code
for structure and spacing; M:640–677 for thumbnails.

**Verification:**
- [ ] Install, then open with Meta+Space. Take a screenshot (`spectacle -b -n -f -o <path>`)
      and compare it side by side with the mockup at 1440×900.
- [ ] No panel appears on click. `grep -n "Shows in" M` returns nothing.
- [ ] Light and dark Plasma colour schemes both stay legible (check the hint
      bar and mini cards).

**Anti-pattern guards:** no fixed hex colours except the hashed project hue;
no `Rectangle` drop shadows on every element.

## Phase 3: Hover focus and Branch A threads

> **How this serves the primary goal:** threads and the hover look answer
> "where else does this window live?" without opening anything. That
> replaced the panel.

**What to implement:**
- **Hover state.** Add `hoveredWindow` (a window or null; ignored while dragging).
  - Grid tiles: copies of that window get an outline. Desktops that don't hold
    it get `opacity: 0.35`.
  - Rail cards: cards not holding it are dimmed. Its desktops in the mini grid are lit.
  - Copy the `has`/`lack` logic from mockup `applyFocus()`, using the
    `placement` map from Phase 1 for per-project desktops.
- **Threads overlay:** one item above the board.
  - Use `Shape` + `ShapePath`, or a `Canvas` if Shapes is missing.
  - Port `linkSvg()`:
    - arcs between the copies;
    - per project: a trunk to a junction 16 px right of the card, then a branch
      per desktop, or straight into a single desktop;
    - a ring per desktop target;
    - the start copy chosen with the minimum-cost loop.
  - Positions come from `mapToItem(overlay, …)`.
- **Default:** every linked window's threads at opacity 0.18. On hover: only the
  hovered window's threads, solid. `linked` = in more than 1 project, or on
  more than 1 desktop in any project.
- **Follow during animations:** a `FrameAnimation`, running while
  `gridVal`, zoom, or a hover scale animates, requests repaint. Otherwise
  repaint on hover or model change.

**Docs to copy from:** mockup `linkSvg`, `hints`, `applyFocus`, `follow`.

**Verification:**
- [ ] Put a test window in 2 projects on 2 desktops. Faint threads show at rest;
      hovering it shows solid threads, an outline and dimming.
- [ ] During open/close zoom, threads stay attached (record a screen capture).
- [ ] With no linked windows, no overlay is painted (check the item count or
      paint calls with a debug `console.count`, then remove it).

## Phase 4: Mouse actions

> **How this serves the primary goal:** click-to-go and the quick
> remove/close/all-desktops gestures are the fast path.

**What to implement:** on each grid tile's `MouseArea`:
- **Left click:** a 250 ms `Timer`, then `goTo(project, desktop, window)`. That
  switches the activity and desktop, activates the window, then closes the board.
  The `switchTo` flow (M:130–136) already does this ordering.
- **Double-click:** stop the timer, then toggle all desktops in this project
  through `setPlacement`.
- **Middle:** `removeHere(w, project, desktop)`, the mockup function.
  - On more than 1 desktop: remove that desktop.
  - Otherwise, in more than 1 project: remove that project.
  - Otherwise: `closeWindow()`.
- **Ctrl+middle:** `closeWindow()`.
- **Rail card:** a `HoverHandler` with a 150 ms timer selects that project
  (`hoverPick`), ignored while dragging.
- Every change goes through `remember()` and shows the notice with Undo (M:917).

**Verification (manual, live):**
- [ ] Each gesture works.
- [ ] Ctrl+Z undoes each one, except a close, which is final. Matches the mockup.

## Phase 5: Drag with Magnet feel

> **How this serves the primary goal:** dragging is how windows get organised
> across projects. These are the exact semantics the review settled on.

**What to implement:**
- **Replace** the current drag (M:254–280, M:694–723).
  - Keep the `MouseArea` threshold pattern.
  - Drag state as in mockup `startDrag`: `from`, `ps0`, `ds0`, `ds`, `hotP`,
    `hotD`, `ctrl`, `spring`.
  - Hit-test the rail and grid as today (`rail.mapFromItem` + `railList.itemAt`,
    `grid.childAt`).
- **Semantics:** port `moveDrag`, `ctrlOn`, `spring` (450 ms, Ctrl or not),
  `marks` (tip text and highlight) and `endDrag` (decision 1) line for line.
  Writes go through `setPlacement`.
- **Ghost:** the existing ghost item (M:835) becomes a `WindowThumbnail` of the
  dragged window, scaled from its tile size.
  - A `FrameAnimation` drives `gTick`: the grab offset eases out over 180 ms;
    over a target, it leans 30 % toward it and scales to the landing size
    (card: width/3.3, desktop: width×0.42); position lerp 0.45, scale lerp
    0.22; tilt clamped to ±8°.
  - The source tile shows a dashed hole while lifted.
- **Landing:** after the model updates, find the window's new tile (nearest one),
  or the mini-desktop cell on the destination card. Animate the ghost there
  over 300 ms with `Easing.OutExpo`, then hide it.
- **Reduced motion:** when `Kirigami.Units.longDuration === 0` (Plasma's
  animation speed set to instant), skip tilt, lean and lag, and fade over 120 ms.
- **Esc** during a drag cancels and returns to the starting project. Ctrl press
  or release without motion updates `ctrl` through `handleKey`.

**Docs to copy from:** mockup `press`, `startDrag`, `moveDrag`, `ctrlOn`,
`spring`, `marks`, `endDrag`, `gStart`, `gTick`, `land`.

**Verification (manual, live; run the mockup's five scripted cases by hand):**
- [ ] Ctrl-drag into project B, then drop on desktop 3: in B on desktop 3 only,
      and project A unchanged.
- [ ] Ctrl-sweep desktops 4 and 5 in the starting project: added there, other
      projects unchanged.
- [ ] Plain move to desktop 7: only this project changes.
- [ ] Plain hold over a card, then drop on a desktop: that project only, that desktop.
- [ ] Undo after each one restores the previous state.
- [ ] Esc mid-drag: the ghost flies home and nothing changes.

**Anti-pattern guards:** no `DragHandler` rewrite; never write `activities`
during the drag, only on release.

## Phase 6: Keyboard

> **How this serves the primary goal:** the board stays keyboard-first now
> that the panel is gone.

**What to implement:** rewrite `handleKey` (M:376–418) to the mockup map (decision 6).
- Tab/Shift+Tab cycle a focused window through the current grid in reading
  order. The focused window gets the same look as hover.
- The key-hint bar switches to the focused-window hints while a window is focused.
- Keep the Esc cascade: drag, then delete dialog, then rename, then focused
  window, then close.

**Verification:**
- [ ] Every key in decision 6 does its action.
- [ ] The search field still receives typing.
- [ ] Esc unwinds one level at a time.

## Phase 7: Install and final verification

> **How this serves the primary goal:** proves the board works on the real
> desktop, not only in the mockup.

- **Install** (through a subagent, per `CLAUDE.md`): the repo's Home Manager
  switch, plus an effect reload.
  - Activation already unloads and reloads `project-board-*` (default.nix D:37–46).
  - Subagent prompt: "Run the home-manager switch for this host from
    /home/david/github/NixConfig; report success or the first error line."
- **Checks:**
  - [ ] Re-run every checklist above in one sitting.
  - [ ] `journalctl --user -b | grep -iE "qml|project-board"` is clean.
  - [ ] Screenshots of the rest, hover, Ctrl-drag tip and landing states.
  - [ ] Motion review: record the drag (`spectacle -R`, or `wf-recorder` if
        available), then have the `impeccable-motion-reviewer` subagent check
        it, in normal and reduced-motion settings.
  - [ ] grep: no `Shows in`, no hex colours other than the hue helper, no
        `Qt.labs.settings`.
- **Docs:** update `docs/spec-project-switcher.md` (panel removed,
  click/drag/keys, per-project desktops) and `readme.md` shortcuts if they changed.
- Ask before committing.

## Risks

| Risk | Impact | Mitigation |
|---|---|---|
| Windows flicker when desktops are re-applied after an activity switch | Med | Pre-apply hidden windows before the switch (Phase 1). If shared windows still flash, accept it or drop decision 2 and ask David |
| `placement` is lost when KWin restarts | Low | V1 accepts it; windows fall back to normal KWin behaviour |
| `Shape` not available in the effect | Low | `Canvas` fallback |
| Live thumbnails in every mini-card cost GPU | Med | Mini cards use small `WindowThumbnail`s; if there is lag, show the static `DesktopBackground` plus app icons instead |
| 943-line file grows hard to edit | Med | Split into `contents/ui/*.qml` components only if a phase needs it (KWin loads siblings from `contents/ui`) |

## Not now

- Persisting per-project desktops across KWin restarts.
- Multi-select drag.
- A keyboard way to add a window to another project.
- Moving the hashed project colour into a user setting.
