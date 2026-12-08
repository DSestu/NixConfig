# Implementation Plan: Project activities — V1

> **Superseded (2026-12-08):** the Meta+Space popup and Meta+Shift+Space move described here were replaced by the project board, see `docs/spec-project-switcher.md`. The panel widget now only shows the project name, and `kde-projects` is gone.

Source spec: `docs/spec-project-activities.md`. Tasks: `tasks/todo-project-activities.md`.

## Overview

One Plasma activity per project. A panel widget (`local.projects`) opens a
search popup on Meta+Space to switch to or create a project; a second instance
of the same widget, in move mode, sends the focused window there on
Meta+Shift+Space. A small CLI (`kde-projects`) does the D-Bus and
desktop-scripting work, so every action can be tested from a shell. The KWin
script `kwin-carry` gains the always-everywhere rule (Slack) and Meta+Shift+X.

## Architecture Decisions

- **CLI as the engine, QML as the face.** `kde-projects list|switch|new|copy`
  (busctl + jq to ActivityManager, `evaluateScript` to plasmashell). The widget
  calls it through the `executable` data engine, like `local.shortcuts` calls
  `kde-keys`. Reason: testable without a UI, one code path for Kali and NixOS.
- **Panel name** from QML `ActivityInfo { activityId: ":current" }` (live, no
  polling).
- **Move** uses `TasksModel.requestActivities` in QML; the target window is the
  last *valid* `activeTask`, kept as a persistent index, because the popup
  itself takes focus when it opens.
- **Copy after switch.** `new` adds the activity, switches to it, then copies
  widgets (recursive config), `ItemGeometries-*` (applet ids remapped) and
  wallpaper from the activity it was created from. Waits up to 3 s for the new
  containment. Skips the copy if the target already has widgets: it never
  overwrites anything.
- **Two widget instances, one plugin**: `config/main.xml` key `move` (bool).
  A plugin has one global shortcut per instance, so the second key needs the
  second instance.
- **alwaysEverywhere** lives in `modules/home/kwin-carry/default.nix` (where the
  rule runs), substituted into the QML at build time; it is part of the plugin
  hash, so a change reloads cleanly. No module option: one consumer.
- **Kali panel** isn't Nix-owned: the two widgets are added once by a desktop
  script (live state, like the existing `local.shortcuts`). NixOS gets them
  from `plasma-appletsrc.nix`.

### Changes after the adversarial review (doubt-driven, 1 cycle)

- `new <name> --stay` for move mode: create + copy without switching (criterion 3).
  Copy targets an inactive containment directly: the probe shows inactive
  activities already have theirs (`desktopsForActivity` exists).
- Primary desktop = containment whose config `lastScreen` is 0 (scripting has no
  `activity`/`lastScreen` property, but both are readable config keys). Same
  rule fixes `desktop-layout.js` for `screen = -1`.
- Name reaches the shell single-quoted (`'` escaped); empty names rejected; a
  busy flag stops a double Enter from creating twice.
- Move target = the window active *when the shortcut fired*, stored by its
  `WinIdList` and looked up again at Enter; no active window → popup says so.
- The list always ends with an explicit "Create “x”" row unless an exact
  (case-insensitive) match exists, so "api" can be created beside "api-gateway".
- Carry outlines also check the activity (they would float over hidden windows
  in other activities) — folded into Task 4.
- Copy never copies global shortcuts (they are not in widget config; verified).
- Kali panel script is idempotent (skips if `local.projects` is already there).
- Trade-off kept: the widget install restarts plasmashell when its files change
  (same as `local.shortcuts`); announced in the PR.

## Task List

### Phase 1: Engine
- [x] Task 1: `kde-projects` CLI + `copy-desktop.js` + Nix module

### Checkpoint A
- [ ] HM build OK; `kde-projects new zz-test` gives an activity with the same widgets and wallpaper; test activity removed

### Phase 2: Popup
- [x] Task 2: `local.projects` switch mode (popup, filter, create, panel name)
- [x] Task 3: Move mode (second instance, Meta+Shift+Space)

### Checkpoint B
- [ ] Criteria 1, 2, 3, 6 checked live on Kali

### Phase 3: Window rules and NixOS
- [x] Task 4: kwin-carry: alwaysEverywhere (Slack) + Meta+Shift+X
- [x] Task 5: NixOS wiring: panel entries, layout fix (screen −1), imports

### Checkpoint C (complete)
- [ ] All 8 success criteria; `nixos-desktop` evaluates; PR merged

## Risks and Mitigations

| Risk | Impact | Mitigation |
|------|--------|------------|
| Popup steals focus → no "focused window" for move | High | Track last valid `activeTask` (persistent index); verify live in Task 3 |
| New activity's containment not created until shown | Med | Copy after switch, poll ≤3 s |
| `configGroups` not recursive / relative | Med | Probe on a systemmonitor widget in Task 1 |
| Meta+Space grabbed elsewhere (IME) | Low | kglobalshortcutsrc free; no ibus/fcitx running |
| plasmashell restart on widget install | Low | Same as `local.shortcuts`; only when files change |

## Open Questions

None blocking (autopilot assumptions are listed in the PR summary).
