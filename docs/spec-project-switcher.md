# Spec: Project switcher (mission board) — V1

Status: approved (2026-12-07; open questions resolved below)

Builds on [`spec-project-activities.md`](spec-project-activities.md) (shipped,
PR #438): one Plasma activity per project, sharing the 3×3 desktop grid.
Approved design: direction A in
[`project-switcher-mockups.html`](project-switcher-mockups.html), drag model in
[`project-switcher-drag.html`](project-switcher-drag.html).

## Objective

The V1 popup only switches, creates and sends one window to one project.
Everything else is scattered: Meta+Q switches but can't delete, nothing puts a
window in several projects, and Meta+Tab's grid only shows the current project.

V1 of the switcher is one full-screen board that does all of it:

```
┌ projects rail ┐┌ selected project: 3×3 desktop grid ┐┌ window panel ┐
│ Find or create││ [1][2][3]                            ││ T3 Code       │
│ ● Kde (here)  ││ [4][5][6]   windows as thumbnails    ││ Shows in:     │
│ ● api-gateway ││ [7][8][9]                            ││ ☑ Kde         │
│ ● bi-roadmap  ││                                      ││ ☐ api-gateway │
└───────────────┘└──────────────────────────────────────┘└───────────────┘
```

User stories:

1. **Meta+Space** (or **Meta+A**) opens the board on the current project, search focused.
   Typing filters the rail; ↑/↓ selects a project and the grid shows *its*
   desktops and windows; Enter switches to it.
2. Typing a name nothing matches shows "Create “name”"; Enter creates the
   project and switches to it (widgets and wallpaper copied, as in V1).
3. Clicking a desktop in the grid switches to that project **and** that
   desktop. Clicking a window selects it (window panel); double-clicking it
   switches there and focuses it.
4. **Rename**: F2 (or the project's menu) edits the name in place.
5. **Delete**: Delete (or the menu) asks for confirmation and where the
   project's windows go: another project (default: the one you were in
   before), or close them. Windows that are also in other projects just lose
   this one. You can't delete the project you're in, or the last one.
6. **Drag a window onto several projects** (the drag storyboard): grabbing a
   window turns the rail into a drop tray; passing over a project adds it,
   passing back off removes it; releasing on the tray applies it. Alt+release
   moves instead of adds. Esc cancels. The window keeps its desktop.
7. **Ctrl+Z** undoes the last window change (drag, tick, move) while the board
   is open. A notice after each change says what happened and offers Undo.
8. **Window panel**: for the selected window, "Shows in" checkboxes (Space
   ticks, Enter applies) and an "Every project" switch (same as Meta+Shift+X).
9. **Meta+Shift+Space** opens the board with the focused window already
   selected in the window panel, so moving or adding it is keyboard-only.
10. Esc or a click outside a control closes the board with nothing changed
    (except changes already applied, which Ctrl+Z can still undo before close).

## Tech Stack

- **KWin declarative effect** (QML `SceneEffect`, Plasma 6.6), installed like
  `modules/home/kwin-carry`: content-hashed plugin id, enabled by key in
  `kwinrc`. Verified present on Kali's KWin: `SceneEffect`, `WindowThumbnail`,
  `WindowModel`, `WindowFilterModel` (filters by activity and desktop),
  `DesktopBackground`, plus the `WindowHeap` private component KWin's own
  Overview uses.
- A KWin effect draws over every window and can drag window thumbnails, which a
  Plasma widget popup can't; it also sees windows in other projects.
- **Window changes**: `window.activities = [...]` (empty = every project), as
  kwin-carry already does.
- **Project changes**: `DBusCall` to `org.kde.ActivityManager`
  (`AddActivity`, `SetActivityName`, `RemoveActivity`, `SetCurrentActivity`),
  the same service `kde-projects` uses.
- **New-project widget copy**: unchanged; the panel widget's
  `kde-projects settle` still runs on the first visit.

## Commands

```sh
home-manager switch --flake .#david        # Kali: install + reload the effect
nix build .#nixosConfigurations.nixos-desktop.config.system.build.toplevel --no-link --dry-run
# Toggle the effect by hand while testing
qdbus org.kde.KWin /Effects org.kde.kwin.Effects.toggleEffect <effect-id>
```

Per `CLAUDE.md`, the two nix commands run in a subagent.

## Project Structure

```
modules/home/kde-switcher/
  default.nix               → install the effect (hashed id), enable it,
                              bind Meta+Space, Meta+A, Meta+Shift+Space;
                              unbind Meta+A from "Walk through activities"
  free-keys.js              → frees the keys from the panel widgets, removes
                              the move instance
  effect/metadata.json
  effect/contents/ui/main.qml → SceneEffect: rail, grid, window panel, drag,
                                undo (one file: the parts share all state)
modules/home/kde-activities/        → panel widget loses its shortcuts and the
                                      move instance; keeps name + settle
modules/nixos/kde/plasma-appletsrc.nix → drop the move-mode panel entry
modules/nixos/kde-suite.nix, flake.nix → import ../home/kde-switcher
```

## Code Style

Same as `kwin-carry`: QML against `org.kde.kwin`, Kirigami theme colors only
(no fixed colors), one-line *why* comments, `shortcut:` comments for known
limits. Example of the core window change:

```qml
// Add projects, never drop the ones the window is in (Alt moves instead).
function applyDrop(w, picked, move) {
    const before = Array.from(w.activities);
    w.activities = move ? picked : Array.from(new Set(before.concat(picked)));
    undo.push({ window: w, activities: before });
}
```

## Testing Strategy

- **First task proves the risk**: a bare `SceneEffect` showing `WindowThumbnail`
  for a window in an inactive project. If KWin doesn't render those, the grid
  shows icon + title cards for inactive projects (live thumbnails only for the
  current one), and the spec is updated before going further.
- **Build-time**: the module builds; `nixos-desktop` evaluates.
- **Live on Kali**: each success criterion checked once with throwaway projects
  (`zz-*`), announced before anything changes focus or projects; all removed
  afterwards.
- Pure logic (drop merge, undo stack, delete destination) stays in small
  functions; no UI test harness exists for KWin effects in this repo.

## Boundaries

- **Always**: Kali and NixOS identical; clean up test projects; keep the
  window's desktop on every project change.
- **Ask first**: deleting or renaming real projects (Kde, xp feel, test);
  restarting KWin or plasmashell; changing Meta+Tab, Meta+W, Meta+G or Meta+Q.
- **Never**: leave a window in zero projects; declare projects in Nix; close
  windows without the explicit delete choice.

## Success Criteria

1. Meta+Space and Meta+A open the board within 300 ms, search focused, current project
   selected; Esc closes it with nothing changed.
2. Selecting another project in the rail shows its 3×3 grid with its windows
   (thumbnails, or icon cards if the first task says so).
3. Enter, desktop click and window click switch project (and desktop/window).
4. Create, rename and delete work from the board; delete moves single-project
   windows to the chosen project or closes them, and refuses the current/last
   project.
5. Dragging one window over two projects and releasing leaves it in the
   original project plus both; Alt+release leaves it in only the two; Esc
   leaves it unchanged; it keeps its desktop in every case.
6. Ctrl+Z after any window change restores its previous projects.
7. Meta+Shift+Space opens with the focused window selected; Space/Enter in the
   window panel change its projects without the mouse.
8. Every control has a keyboard path and an accessible name.
9. The panel still shows the project name; a new project still gets the
   widgets and wallpaper copied.

## Out of Scope (Deferred)

- Dragging windows between desktops inside the grid: KWin's Grid View does it.
- Replacing Meta+Tab / Meta+W / Meta+G / Meta+Q: leave those KWin views alone.
- Multi-select drag (Ctrl+click several windows): V2, after the single drag
  feels right.
- Project colors and icons beyond the automatic dot.
- Auto layouts and auto-opening a project's apps (still deferred from V1).

## Known Limits (V1 as shipped)

- Keys are set once (marker `~/.local/state/kde-projects/board-keys-done`), so
  rebinding them in System Settings sticks; delete the marker to reapply.
- The grid shows desktops at the whole virtual screen's aspect; with several
  monitors each cell shows all of them side by side.

## Resolved Questions

1. **Meta+A** opens the board too (it replaces "Walk through activities");
   Meta+Tab and Meta+G stay on KWin's Grid View (changed after a first try
   with Meta+Tab).
2. **Delete destination** defaults to the project you were in before; the
   dialog still lets you pick another or close the windows.
3. **Panel move icon** is removed; Meta+Shift+Space opens the board instead.
