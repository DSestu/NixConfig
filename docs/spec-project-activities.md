# Spec: Project activities (meta-workspaces) — V1

> **Superseded (2026-12-08):** the Meta+Space popup and Meta+Shift+Space move described here were replaced by the project board, see `docs/spec-project-switcher.md`. The panel widget now only shows the project name, and `kde-projects` is gone.

Status: approved (2026-12-07; open questions resolved with the recommendations)

Since the project board ([`spec-project-switcher.md`](spec-project-switcher.md)):
Meta+Space, Meta+A and Meta+Shift+Space open the board; the panel widget
only shows the project name, and the move instance is gone.

## Objective

David always has several projects open at once, and they all fight for the
same 3×3 virtual-desktop map:

```
[ web/term ][ web/term ][ web/term ]
[   code   ][ CODE ★   ][   code   ]
[  chat    ][ servers  ][ servers  ]
```

V1 makes each project a Plasma activity: a full copy of that map holding only
that project's windows. Projects are created and switched on the fly from a
keyboard popup; Nix owns the machinery (popup, keys, rules, widget and wallpaper
copying), never the list of projects. Works the same on Kali (standalone Home
Manager) and the NixOS profiles.

User stories:

1. Press **Meta+Space**, type part of a project name, press Enter → that
   project's activity is shown.
2. In the same popup, type a name nothing matches, press Enter → a new project
   activity with that name is created and shown. Its primary desktop already has
   the widgets (same layout) and the wallpaper of the activity it was created
   from.
3. Press **Meta+Shift+Space** → the same popup, in *move* mode: Enter sends the
   focused window to the chosen (or new) project; you stay where you are.
4. Slack is in every activity, always, without doing anything. Adding another
   app to that set is one line in Nix.
5. Press **Meta+Shift+X** → the focused window toggles between "all activities"
   and "this activity only" (a picture-in-picture video, for example). Mirrors
   Meta+X, which does the same for desktops.
6. The panel shows the name of the current project, so it is always clear which
   one you are in. Clicking it opens the popup.

## Tech Stack

- Plasma 6.6 / KWin 6.6 (Kali: Debian packages; NixOS: nixpkgs).
- **Popup**: a Plasma widget (QML, `Plasma/Applet`), same pattern as
  `modules/home/kde-keys`. Uses `org.kde.activities` (`ActivityModel`:
  names, `addActivity`, `setCurrentActivity`) and `org.kde.taskmanager`
  (`TasksModel`: `activeTask`, `requestActivities`) — both verified present.
- **Always-in-all-activities and the Meta+Shift+X toggle**: the existing KWin
  script `modules/home/kwin-carry` (window `activities = []` means all).
- **Widget and wallpaper copy**: Plasma desktop scripting via
  `org.kde.PlasmaShell.evaluateScript`, same API as
  `modules/nixos/kde/desktop-layout.js`.
- Home Manager modules only; NixOS gets them through `modules/nixos/kde-suite.nix`
  and the panel entry through `plasma-appletsrc.nix`.

## Commands

```sh
# Kali: build, install, reload KWin script and widget
home-manager switch --flake .#david
# NixOS: must still evaluate
nix build .#nixosConfigurations.nixos-desktop.config.system.build.toplevel --no-link --dry-run
# Run a desktop script by hand (copy step, layout)
dbus-send --session --print-reply --dest=org.kde.plasmashell /PlasmaShell \
  org.kde.PlasmaShell.evaluateScript string:"$(cat <file>.js)"
```

Per `CLAUDE.md`, the two nix commands run in a subagent.

## Project Structure

```
modules/home/kde-activities/
  default.nix            → widget install (copied, not linked: QML mtime cache),
                           alwaysEverywhere list, copy script wiring
  plasmoid/              → widget local.projects (popup: switch / create / move)
  copy-desktop.js        → clones widgets (+config, layout) and wallpaper from
                           one activity's primary desktop to another's
  add-to-panel.js        → Kali: adds the two panel instances once (idempotent)
modules/home/kwin-carry/ → + alwaysEverywhere rule, + Meta+Shift+X toggle
modules/nixos/kde/plasma-appletsrc.nix → panel entry for local.projects
modules/nixos/kde/desktop-layout.js    → fix: inactive activities report
                                          screen -1 (use lastScreen)
```

Architecture diagram: [`project-activities.html`](project-activities.html).

## Code Style

Same as the shipped KDE modules: QML with `Workspace`/`PlasmoidItem`,
one-line *why* comments, `shortcut:` comments for known limits, Nix module
reads its sibling files (`./plasmoid`, `./copy-desktop.js`). Example of the
intended always-everywhere list:

```nix
# Apps shown in every activity (KWin resourceClass).
alwaysEverywhere = ["slack"];
```

## Testing Strategy

- **Build-time**: the module builds and `nixos-desktop` evaluates.
- **Live, on the Kali session**, with read-only KWin/Plasma probes (as used for
  carry mode), each criterion below checked once. Probes that change focus or
  desktops are announced first, and none run while David is typing.
- No automated UI tests: Plasma widgets and KWin scripts have no test harness in
  this repo; the logic that can be pure (name matching, copy plan) stays small.

## Boundaries

- **Always**: keep Kali and NixOS behaviour identical; announce before touching
  the live session (focus, desktops, activities); clean up any test activity.
- **Ask first**: deleting or renaming an existing activity ("Kde", "xp feel");
  changing existing shortcuts; restarting plasmashell or KWin.
- **Never**: declare the project list in Nix; touch windows of other activities
  except through the explicit move/toggle actions.

## Success Criteria

1. Meta+Space opens the popup with the search field focused; typing filters
   activities by name (case-insensitive, substring); Enter switches.
2. Enter with no match creates the activity, switches to it, and its primary
   desktop has the same widgets, sizes and wallpaper as the activity it was
   created from, within ~3 s.
3. Meta+Shift+Space + Enter moves the focused window to the chosen activity; the
   current activity does not change; the window keeps its virtual desktop.
4. A newly opened Slack window is in all activities; an already open one is too
   after the switch that installs this.
5. Meta+Shift+X on a window in one activity makes it visible in all; pressing it
   again puts it back in the current activity only.
6. The panel shows the current activity's name and updates on switch.
7. On NixOS, widgets on an inactive activity are no longer sized from screen
   `-1` (layout script fix).
8. Nothing about the project list is written to Nix; creating/removing
   activities needs no rebuild.

## Known Limits (V1 as shipped)

- A system monitor widget added by script has no face controller until
  plasmashell restarts, so a new project's monitors stay blank until the next
  login (KDE side; see the `shortcut:` in `copy-desktop.js`).
- On Kali the panel widgets land at the end of the panel (a scripted
  `AppletOrder` is overwritten by the live layout).

## Out of Scope (Deferred)

- Auto layouts and auto-opening a project's apps — next discussion, after V1.
- Per-activity number or arrangement of desktops — Plasma 6 shares desktops.
- Deleting / stopping projects from the popup — Meta+Q already does it.
- Carry mode (Meta+Y) across activities — move/toggle cover it for V1.

## Resolved Questions

1. **NixOS "Kde" / "xp feel" activities** in `plasma.nix` (`kactivitymanagerdrc`):
   kept as is for V1. "Kde" is the main activity. Known side effect:
   `currentActivity` brings you back to "Kde" at each login. New projects are
   still never declared in Nix.
2. **Move mode key**: a Plasma widget has one global shortcut, so
   Meta+Shift+Space uses a second widget instance (a second small panel icon).
3. **Panel name** (story 6): kept.
