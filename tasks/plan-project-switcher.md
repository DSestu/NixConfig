# Plan: Project switcher (mission board)

Source spec: [`docs/spec-project-switcher.md`](../docs/spec-project-switcher.md)

## Primary goal

Meta+Space (or Meta+A) opens one board where David sees every project's
desktops and windows, switches, creates, renames and deletes projects, and
drags a window onto several projects at once, with undo.

## Phase 0: Documentation discovery (done)

> **How this serves the primary goal:** the board is a KWin effect; building on
> APIs that don't exist would waste every later phase.

Allowed APIs (KWin `Plasma/6.6` source, local copies in the session scratchpad):
- Effect package: `metadata.json` with `KPackageStructure: "KWin/Effect"`,
  `X-Plasma-API: "declarativescript"`, `KPlugin.Id`; `contents/ui/main.qml`
  rooted at `SceneEffect`. Installed at `~/.local/share/kwin/effects/<id>/`,
  enabled by `kwinrc [Plugins] <id>Enabled=true` (examples/quick-effect).
- `SceneEffect { visible; delegate }`; attached `SceneView.screen`. KWin grabs
  the keyboard while visible and forwards keys to the focused item; delegate
  root is a `FocusScope { focus: true }` (overview `Main.qml`).
- `WindowThumbnail { client: window }`; `WindowModel` roles `window`,
  `desktop`, `activity`; `WindowFilterModel { activity; desktop; windowType;
  minimizedWindows }`.
- `Workspace.currentActivity` (writable), `Workspace.activities`,
  `Workspace.desktops`, `Workspace.currentDesktop` (writable);
  `Window.activities` (writable, `[]` = all).
- `DBusCall { service; path; dbusInterface; method; arguments; call();
  finished(returnValue); failed() }` and `ShortcutHandler { name; text;
  sequence; activated() }`, both in `org.kde.kwin` and usable from effects.
- Shortcuts: kglobalaccel `setForeignShortcut(as actionId, ai keys)` (verified
  by introspection); key ints Meta+G 268435527, Meta+Tab 285212673,
  Meta+Space 268435488, Meta+Shift+Space 301989920.

Anti-patterns: no `Workspace.activityList` style guesses; no fixed colors
(Kirigami theme); no `QtQuick.Controls` assumptions beyond `TextField`.

## Phase 1: Spike + module skeleton

> **How this serves the primary goal:** proves the one open risk (thumbnails of
> windows in other projects) and installs an effect the later phases fill.

- `modules/home/kde-switcher/default.nix`: copy the kwin-carry install pattern
  (hashed id, `xdg.dataFile."kwin/effects/<id>"`, kwinrc key, unload old ids,
  D-Bus reconfigure).
- `effect/contents/ui/main.qml`: SceneEffect showing a thumbnail of a window
  whose `activities` excludes the current one.
- Verify: effect loads; screenshot shows the thumbnail (or record the fallback).

## Phase 2: Board (rail, grid, window panel, keyboard)

> **How this serves the primary goal:** this is the board itself: switch,
> create, rename, delete, browse other projects' desktops.

- Rail: search, filtered projects, "Create “x”" row, F2 rename, Delete with
  destination dialog. Project ops via `DBusCall` to ActivityManager.
- Grid: 3×3 `WindowFilterModel` per desktop for the selected project.
- Window panel: "Shows in" checkboxes, "Every project" switch.
- New project: after switching, run `copy-desktop.js` through PlasmaShell
  `evaluateScript`, retrying while it prints `wait:` (same as `kde-projects settle`).
- Verify: success criteria 1–4, 7, 8 live with `zz-*` projects.

## Phase 3: Drag onto several projects + undo

> **How this serves the primary goal:** the drag interaction David asked for.

- Drag a thumbnail; rail becomes tray; sweep adds/removes; release applies;
  Alt moves; Esc cancels; notice + Ctrl+Z undo stack.
- Verify: criteria 5, 6.

## Phase 4: Keys and panel wiring (Kali + NixOS)

> **How this serves the primary goal:** Meta+Space/Meta+A/Meta+Shift+Space
> must reach the board, not the old popup or Grid View.

- Activation: clear the `local.projects` widget shortcuts, remove the move
  instance, free Meta+A from "Walk through activities", set the board's keys.
- `add-to-panel.js`: one instance, no shortcut. `plasma-appletsrc.nix`: drop the
  move entry and the shortcut. `plasma.nix`: board keys, "next activity" unbound.
- Import the module in `flake.nix` (Kali) and `kde-suite.nix` (NixOS).

## Phase 5: Verify

> **How this serves the primary goal:** proves all of it works on the real
> session and still builds on NixOS.

- Home Manager switch (subagent); NixOS dry-run build (subagent).
- Walk the 9 success criteria; clean up `zz-*` projects.
- Code review, then commit flow.
