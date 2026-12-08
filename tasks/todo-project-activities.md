# TODO — project activities V1

> **Superseded (2026-12-08):** the Meta+Space popup and Meta+Shift+Space move described here were replaced by the project board, see `docs/spec-project-switcher.md`. The panel widget now only shows the project name, and `kde-projects` is gone.

Plan: `tasks/plan-project-activities.md`. Spec: `docs/spec-project-activities.md`.

## Task 1: `kde-projects` CLI and desktop copy
- Acceptance: `list` prints `id<TAB>name<TAB>current` rows; `new <name>` creates,
  switches, copies widgets + layout + wallpaper, prints the id; `copy` refuses
  a target that already has widgets.
- Verify: HM build in a subagent; live `kde-projects new zz-test` then remove it.
- Files: `modules/home/kde-activities/{default.nix,copy-desktop.js}`, `flake.nix`.
- Size: S.

## Task 2: `local.projects` switch mode
- Acceptance: Meta+Space opens the popup with focus in search; case-insensitive
  substring filter; Enter switches; Enter with no match creates; Esc closes;
  ↑/↓ move the selection; panel shows the current activity name.
- Verify: live on Kali (announced first).
- Files: `modules/home/kde-activities/plasmoid/**`, `default.nix`.
- Size: M.

## Task 3: Move mode
- Acceptance: second instance with `move=true`, Meta+Shift+Space; Enter moves
  the focused window, current activity unchanged, desktop unchanged.
- Verify: live, with a throwaway window (`kwrite`).
- Files: `plasmoid/contents/ui/main.qml`, `plasmoid/contents/config/main.xml`.
- Size: S.

## Task 4: kwin-carry rules
- Acceptance: Slack windows (new and already open) in all activities;
  Meta+Shift+X toggles all/current activity on the focused window, with OSD.
- Verify: HM build; live check on Slack and a throwaway window.
- Files: `modules/home/kwin-carry/{default.nix,script/contents/ui/main.qml}`.
- Size: S.

## Task 5: NixOS wiring
- Acceptance: panel has both instances with their shortcuts; desktop-layout.js
  falls back to screen 0 when `desktop.screen < 0`; `kde-suite.nix` imports the
  module; `nixos-desktop` evaluates.
- Verify: dry-run build in a subagent.
- Files: `modules/nixos/kde/{plasma-appletsrc.nix,desktop-layout.js}`, `modules/nixos/kde-suite.nix`.
- Size: S.
